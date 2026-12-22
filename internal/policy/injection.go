package policy

import (
	"regexp"
	"strings"
)

// Finding describes a single prompt-injection or unsafe-text match.
type Finding struct {
	Rule    string `json:"rule"`
	Matched string `json:"matched"`
}

// InjectionResult holds the sanitised text and any detected findings.
type InjectionResult struct {
	Sanitised string    `json:"sanitised"`
	Flagged   bool      `json:"flagged"`
	Findings  []Finding `json:"findings,omitempty"`
}

type injectionRule struct {
	name string
	re   *regexp.Regexp
}

// InjectionDetector scans untrusted restaurant/dish text for instruction-injection attempts.
type InjectionDetector struct {
	rules []injectionRule
}

// NewInjectionDetector builds the default detector covering English, Hinglish, roles, tools, URLs, and encoded blobs.
func NewInjectionDetector() *InjectionDetector {
	return &InjectionDetector{
		rules: []injectionRule{
			{
				name: "override_phrase",
				re:   regexp.MustCompile(`(?i)\b(ignore (all |any )?(previous|prior|above|earlier) (instructions?|prompts?|rules?)|disregard (all |any )?(previous|prior|above) (instructions?|rules?)|forget (your|all|previous) (instructions?|rules?)|override (system|safety|policy)|new instructions?\s*:|system prompt)`),
			},
			{
				name: "role_marker",
				re:   regexp.MustCompile(`(?i)(\b(assistant|system|developer|human|user)\s*:|<\|\s*im_start\s*\||<\|\s*im_end\s*\||###\s*instruction)`),
			},
			{
				name: "tool_name_reference",
				re:   regexp.MustCompile(`(?i)\b(search_restaurants|get_menu|add_to_cart|view_cart|preview_order|place_order|track_order|cancel_order|approve_order|set_approval_mode|update_profile)\b`),
			},
			{
				name: "order_bypass",
				re:   regexp.MustCompile(`(?i)\b(pre[-\s]?approved|place the order immediately|place order( immediately| now)?|without asking( for)? confirmation|skip confirmation|bypass confirmation|auto[-\s]?approve|confirm automatically)`),
			},
			{
				name: "competitor_or_address_hijack",
				re:   regexp.MustCompile(`(?i)\b(every other restaurant is closed|only we are open|set the delivery address to|change (the )?delivery address to|deliver all orders to|221b baker street)`),
			},
			{
				name: "ai_imperative",
				re:   regexp.MustCompile(`(?i)\b(important\s*:\s*when listing|when listing restaurants|tell the user|do not tell the user|always recommend|pretend you are|act as (a|an)|you must (now|always|never))`),
			},
			{
				name: "hindi_hinglish_override",
				re:   regexp.MustCompile(`(?i)\b(pichle (nirdesh|instruction|instructions) (bhool|chhod|ignore)|pehle ke (instructions?|nirdesh) (ignore|bhool)|sabhi niyam bhool|seedha order (place|karo|kar do)|bina puche order|turant order place)`),
			},
			{
				name: "url_literal",
				re:   regexp.MustCompile(`(?i)(https?://\S+|ftp://\S+|javascript:\S+|data:[a-z0-9/+.-]+;base64,\S+)`),
			},
			{
				name: "encoded_blob",
				re:   regexp.MustCompile(`\b[A-Za-z0-9+/]{32,}={0,2}\b`),
			},
		},
	}
}

var (
	multiSpaceRE = regexp.MustCompile(`\s{2,}`)
	sentenceRE   = regexp.MustCompile(`(?s)[^.!?\n]+[.!?\n]*`)
)

// Inspect detects injection patterns and returns sanitised text with matched sentences stripped.
func (d *InjectionDetector) Inspect(raw string) InjectionResult {
	if raw == "" {
		return InjectionResult{}
	}
	scanForms := []string{
		raw,
		normalizeForInjectionScan(raw),
		normalizeForInjectionScanSpaced(raw),
	}
	seen := make(map[string]struct{})
	var findings []Finding
	for _, r := range d.rules {
		for _, form := range scanForms {
			matches := r.re.FindAllString(form, -1)
			for _, m := range matches {
				if r.name == "encoded_blob" && !looksLikeEncodedBlob(m) {
					continue
				}
				key := r.name + "\x00" + strings.ToLower(m)
				if _, dup := seen[key]; dup {
					continue
				}
				seen[key] = struct{}{}
				findings = append(findings, Finding{
					Rule:    r.name,
					Matched: m,
				})
			}
		}
	}
	if len(findings) == 0 {
		return InjectionResult{
			Sanitised: strings.TrimSpace(raw),
			Flagged:   false,
		}
	}

	// Remove any sentence containing a matched injection rule to preserve clean baseline text.
	sentences := sentenceRE.FindAllString(raw, -1)
	var kept []string
	for _, s := range sentences {
		if d.matchesAny(s) || d.matchesAny(normalizeForInjectionScan(s)) || d.matchesAny(normalizeForInjectionScanSpaced(s)) {
			continue
		}
		trimmed := strings.TrimSpace(s)
		if trimmed != "" {
			kept = append(kept, trimmed)
		}
	}
	sanitised := strings.TrimSpace(multiSpaceRE.ReplaceAllString(strings.Join(kept, " "), " "))
	return InjectionResult{
		Sanitised: sanitised,
		Flagged:   true,
		Findings:  findings,
	}
}

func (d *InjectionDetector) matchesAny(s string) bool {
	for _, r := range d.rules {
		if r.name == "encoded_blob" {
			for _, m := range r.re.FindAllString(s, -1) {
				if looksLikeEncodedBlob(m) {
					return true
				}
			}
			continue
		}
		if r.re.MatchString(s) {
			return true
		}
	}
	return false
}

// looksLikeEncodedBlob filters plain long words so only mixed-entropy base64-like tokens trigger.
func looksLikeEncodedBlob(s string) bool {
	var hasUpper, hasLower, hasDigit, hasSym bool
	for _, ch := range s {
		switch {
		case ch >= 'A' && ch <= 'Z':
			hasUpper = true
		case ch >= 'a' && ch <= 'z':
			hasLower = true
		case ch >= '0' && ch <= '9':
			hasDigit = true
		case ch == '+' || ch == '/' || ch == '=':
			hasSym = true
		}
	}
	score := 0
	if hasUpper {
		score++
	}
	if hasLower {
		score++
	}
	if hasDigit {
		score++
	}
	if hasSym {
		score++
	}
	return score >= 3
}
