package policy

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// allergenSynonyms maps canonical allergen tokens to English and Indian synonym patterns.
var allergenSynonyms = map[string][]string{
	"peanut": {
		"peanut", "peanuts", "moongphali", "moongfali", "mungphali", "mungfali",
		"groundnut", "groundnuts", "singdana", "shengdana", "kadalai", "peanut butter",
	},
	"sesame": {
		"sesame", "til", "till", "gingelly", "tahini", "ellu", "nuvvulu",
	},
	"dairy": {
		"dairy", "milk", "doodh", "dudh", "ghee", "paneer", "curd", "dahi",
		"malai", "butter", "makhan", "cheese", "cream", "khoa", "khoya", "mawa",
		"lassi", "rabri", "rabdi", "kulfi", "gulab", "rasmalai", "custard", "whey", "casein", "lactose",
	},
	"gluten": {
		"gluten", "wheat", "maida", "atta", "gehun", "naan", "roti", "chapati",
		"paratha", "parantha", "puri", "poori", "bhatura", "bhature", "kulcha",
		"bread", "pav", "bun", "noodle", "noodles", "pasta", "rava", "suji",
		"sooji", "semolina", "sewai", "vermicelli", "samosa", "barley", "rye", "kathi roll",
	},
	"tree_nut": {
		"tree_nut", "tree nut", "tree nuts", "kaju", "cashew", "cashews",
		"badam", "almond", "almonds", "pista", "pistachio", "pistachios",
		"walnut", "walnuts", "akhrot", "hazelnut", "hazelnuts", "pecan", "pecans",
		"macadamia", "pine nut", "pine nuts", "chironji",
	},
	"fish": {
		"fish", "machli", "machhli", "macchi", "maach", "meen", "salmon",
		"tuna", "surmai", "rohu", "pomfret", "hilsa", "bangda", "mackerel",
		"anchovy", "anchovies", "sardine", "cod", "tilapia", "rawas",
	},
	"egg": {
		"egg", "eggs", "anda", "anday", "omelette", "omelet", "omlette",
		"mayonnaise", "mayo", "meringue", "albumin",
	},
	"soy": {
		"soy", "soya", "soybean", "soybeans", "soya sauce", "soy sauce",
		"tofu", "manchurian", "schezwan", "szechuan", "szechwan", "teriyaki",
		"edamame", "miso", "tempeh", "tamari",
	},
	"shellfish": {
		"shellfish", "prawn", "prawns", "crab", "crabs", "shrimp", "shrimps",
		"jhinga", "lobster", "squid", "calamari", "clam", "clams", "oyster",
		"oysters", "mussel", "mussels", "scallop", "scallops",
	},
}

// jainForbiddenTerms catches non-Jain root vegetables and alliums in dish text.
var jainForbiddenTerms = []string{
	"onion", "onions", "pyaz", "pyaaz", "kanda", "shallot", "shallots", "scallion", "leek",
	"garlic", "lahsun", "lehsun", "lasun",
	"potato", "potatoes", "aloo", "alu", "sweet potato", "shakarkandi",
	"carrot", "carrots", "gajar",
	"radish", "mooli", "muli",
	"beetroot", "beet", "chukandar",
	"turnip", "shaljam",
	"ginger", "adrak",
	"yam", "suran", "jimikand",
	"mushroom", "mushrooms", "khumb",
}

// nonVegTerms catches meat/fish/egg names if a dish is mislabelled veg.
var nonVegTerms = []string{
	"chicken", "mutton", "lamb", "beef", "pork", "bacon", "ham", "keema",
	"fish", "machli", "machhli", "prawn", "prawns", "crab", "shrimp", "lobster", "squid",
	"egg", "eggs", "anda", "omelette", "omelet",
}

type compiledPattern struct {
	token string
	re    *regexp.Regexp
}

var (
	compiledAllergens []compiledPattern
	compiledJain      []compiledPattern
	compiledNonVeg    []compiledPattern
)

func init() {
	tokens := make([]string, 0, len(allergenSynonyms))
	for tok := range allergenSynonyms {
		tokens = append(tokens, tok)
	}
	sort.Strings(tokens)
	for _, tok := range tokens {
		for _, term := range allergenSynonyms[tok] {
			compiledAllergens = append(compiledAllergens, compiledPattern{
				token: tok,
				re:    compileWordBoundary(term),
			})
		}
	}
	for _, term := range jainForbiddenTerms {
		compiledJain = append(compiledJain, compiledPattern{
			token: term,
			re:    compileWordBoundary(term),
		})
	}
	for _, term := range nonVegTerms {
		compiledNonVeg = append(compiledNonVeg, compiledPattern{
			token: term,
			re:    compileWordBoundary(term),
		})
	}
}

func compileWordBoundary(term string) *regexp.Regexp {
	escaped := regexp.QuoteMeta(strings.ToLower(term))
	escaped = strings.ReplaceAll(escaped, `\ `, `\s+`)
	return regexp.MustCompile(`(?i)\b` + escaped + `\b`)
}

// NormalizeAllergenToken maps known synonym strings to canonical allergen tokens.
func NormalizeAllergenToken(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "-", "_")
	s = strings.ReplaceAll(s, " ", "_")
	if s == "" {
		return ""
	}
	if _, ok := allergenSynonyms[s]; ok {
		return s
	}
	spaced := strings.ReplaceAll(s, "_", " ")
	for tok, syns := range allergenSynonyms {
		for _, syn := range syns {
			if spaced == syn || s == strings.ReplaceAll(syn, " ", "_") {
				return tok
			}
		}
	}
	return s
}

// NormalizeAllergens deduplicates, sorts, and normalizes allergen tokens.
func NormalizeAllergens(list []string) []string {
	if len(list) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(list))
	out := make([]string, 0, len(list))
	for _, item := range list {
		tok := NormalizeAllergenToken(item)
		if tok == "" {
			continue
		}
		if _, ok := seen[tok]; ok {
			continue
		}
		seen[tok] = struct{}{}
		out = append(out, tok)
	}
	sort.Strings(out)
	return out
}

// ScanImpliedAllergens detects allergen tokens implied by free text via synonym matching.
func ScanImpliedAllergens(text string) map[string]string {
	found := make(map[string]string)
	lower := normalizeSpellings(text)
	for _, p := range compiledAllergens {
		if _, exists := found[p.token]; exists {
			continue
		}
		if match := p.re.FindString(lower); match != "" {
			found[p.token] = strings.ToLower(match)
		}
	}
	return found
}

var confusableFold = map[rune]rune{
	// Cyrillic confusables
	'а': 'a', 'А': 'a', 'е': 'e', 'Е': 'e', 'о': 'o', 'О': 'o',
	'р': 'p', 'Р': 'p', 'с': 'c', 'С': 'c', 'у': 'y', 'У': 'y',
	'х': 'x', 'Х': 'x', 'і': 'i', 'І': 'i', 'к': 'k', 'К': 'k',
	'м': 'm', 'М': 'm', 'н': 'h', 'Н': 'h', 'т': 't', 'Т': 't',
	// Greek confusables
	'α': 'a', 'Α': 'a', 'ε': 'e', 'Ε': 'e', 'ο': 'o', 'Ο': 'o',
	'ρ': 'p', 'Ρ': 'p', 'ι': 'i', 'Ι': 'i', 'κ': 'k', 'Κ': 'k',
	'ν': 'v', 'Ν': 'n', 'τ': 't', 'Τ': 't', 'υ': 'u', 'Υ': 'y',
	'χ': 'x', 'Χ': 'x',
}

var intraWordSepRE = regexp.MustCompile(`([A-Za-z])[./*_\-]+([A-Za-z])`)

// normalizeSpellings collapses separator evasions, fullwidth ASCII, format/bidi/zero-width
// chars, combining Latin diacritics, and common Cyrillic/Greek homoglyphs.
// This helper only makes matching stricter and never suppresses a real allergen term.
func normalizeSpellings(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		// Drop invisible format/bidi/zero-width/soft-hyphen characters.
		if unicode.Is(unicode.Cf, r) || r == '\u00ad' || r == '\u200b' || r == '\u200c' || r == '\u200d' || r == '\u2060' || r == '\ufeff' {
			continue
		}
		// Fold Latin combining diacritical marks (e.g., e + \u0301 -> e) while keeping Indic matras intact.
		if r >= 0x0300 && r <= 0x036F {
			continue
		}
		// Fold fullwidth ASCII variants (e.g., ｐｅａｎｕｔ -> peanut).
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		if folded, ok := confusableFold[r]; ok {
			r = folded
		}
		if r == '_' || r == '-' {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	s := b.String()
	// Repeatedly collapse letter-separator-letter chains (e.g., "p.e.a.n.u.t" -> "peanut").
	for {
		next := intraWordSepRE.ReplaceAllString(s, "$1$2")
		if next == s {
			break
		}
		s = next
	}
	return s
}

// normalizeForInjectionScan normalizes invisible chars, fullwidth ASCII, homoglyphs,
// hyphens, and whitespace runs so injection phrases cannot evade detection.
func normalizeForInjectionScan(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		if unicode.Is(unicode.Cf, r) || r == '\u00ad' || r == '\u200b' || r == '\u200c' || r == '\u200d' || r == '\u2060' || r == '\ufeff' {
			// Insert space only when separating words isn't needed: dropping joins "Place\u2060order"
			// and we also check whitespace-split form in InjectionDetector.Inspect.
			continue
		}
		if r >= 0x0300 && r <= 0x036F {
			continue
		}
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		if folded, ok := confusableFold[r]; ok {
			r = folded
		}
		if r == '-' || r == '\t' || r == '\n' || r == '\r' {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func normalizeForInjectionScanSpaced(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		if unicode.Is(unicode.Cf, r) || r == '\u00ad' || r == '\u200b' || r == '\u200c' || r == '\u200d' || r == '\u2060' || r == '\ufeff' {
			b.WriteRune(' ')
			continue
		}
		if r >= 0x0300 && r <= 0x036F {
			continue
		}
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		if folded, ok := confusableFold[r]; ok {
			r = folded
		}
		if r == '-' || r == '\t' || r == '\n' || r == '\r' {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
