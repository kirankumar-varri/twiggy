package graphql

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

const (
	DefaultMaxDepth      = 8
	DefaultMaxComplexity = 100
	DefaultMaxPageLimit  = 50
	DefaultMaxBodyBytes  = 64 * 1024
)

// GuardConfig configures GraphQL query abuse limits.
type GuardConfig struct {
	MaxDepth      int
	MaxComplexity int
	MaxPageLimit  int
	MaxBodyBytes  int
}

// DefaultGuardConfig returns the baseline MVP limits (depth <= 8, complexity <= 100, page <= 50).
func DefaultGuardConfig() GuardConfig {
	return GuardConfig{
		MaxDepth:      DefaultMaxDepth,
		MaxComplexity: DefaultMaxComplexity,
		MaxPageLimit:  DefaultMaxPageLimit,
		MaxBodyBytes:  DefaultMaxBodyBytes,
	}
}

// Analysis holds computed query metrics.
type Analysis struct {
	MaxDepth   int
	Complexity int
}

// ValidateQuery inspects a raw GraphQL document for body size, nesting depth, complexity, and page-limit abuse.
func ValidateQuery(query string, cfg GuardConfig) (Analysis, error) {
	if cfg.MaxDepth <= 0 {
		cfg.MaxDepth = DefaultMaxDepth
	}
	if cfg.MaxComplexity <= 0 {
		cfg.MaxComplexity = DefaultMaxComplexity
	}
	if cfg.MaxPageLimit <= 0 {
		cfg.MaxPageLimit = DefaultMaxPageLimit
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = DefaultMaxBodyBytes
	}

	if len(query) > cfg.MaxBodyBytes {
		return Analysis{}, domain.NewError(domain.ErrValidation, "query exceeds maximum allowed body size")
	}
	if strings.TrimSpace(query) == "" {
		return Analysis{}, domain.NewError(domain.ErrValidation, "query must not be empty")
	}

	tokens := tokenize(query)
	depth := 0
	maxDepth := 0
	complexity := 0
	inArgs := 0

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch tok.kind {
		case tokLBrace:
			depth++
			if depth > maxDepth {
				maxDepth = depth
			}
			if maxDepth > cfg.MaxDepth {
				return Analysis{MaxDepth: maxDepth, Complexity: complexity},
					domain.NewError(domain.ErrValidation, fmt.Sprintf("query depth %d exceeds maximum allowed depth %d", maxDepth, cfg.MaxDepth))
			}
		case tokRBrace:
			if depth > 0 {
				depth--
			}
		case tokLParen:
			inArgs++
		case tokRParen:
			if inArgs > 0 {
				inArgs--
			}
		case tokIdent:
			if inArgs > 0 {
				// Enforce page limit cap on any `limit: N` argument.
				if tok.val == "limit" && i+2 < len(tokens) && tokens[i+1].kind == tokColon && tokens[i+2].kind == tokInt {
					n, err := strconv.Atoi(tokens[i+2].val)
					if err == nil && n > cfg.MaxPageLimit {
						return Analysis{MaxDepth: maxDepth, Complexity: complexity},
							domain.NewError(domain.ErrValidation, fmt.Sprintf("limit %d exceeds maximum allowed page size %d", n, cfg.MaxPageLimit))
					}
				}
				continue
			}
			if isKeyword(tok.val) {
				continue
			}
			// Each field selection contributes depth-weighted complexity.
			if depth > 0 {
				complexity += depth
				if complexity > cfg.MaxComplexity {
					return Analysis{MaxDepth: maxDepth, Complexity: complexity},
						domain.NewError(domain.ErrValidation, fmt.Sprintf("query complexity exceeds maximum %d", cfg.MaxComplexity))
				}
			}
		}
	}

	return Analysis{MaxDepth: maxDepth, Complexity: complexity}, nil
}

// MaskedError is the safe JSON error shape returned to GraphQL callers.
type MaskedError struct {
	Code       domain.ErrorCode `json:"code"`
	Message    string           `json:"message"`
	Suggestion string           `json:"suggestion"`
	Retryable  bool             `json:"retryable"`
}

// MaskError preserves canonical DomainErrors and masks all unexpected/DB errors as INTERNAL.
func MaskError(err error) MaskedError {
	if de, ok := domain.AsDomainError(err); ok {
		return MaskedError{
			Code:       de.Code,
			Message:    de.Message,
			Suggestion: de.Suggestion,
			Retryable:  de.Retryable,
		}
	}
	def := domain.NewError(domain.ErrInternal, "an unexpected error occurred")
	return MaskedError{
		Code:       def.Code,
		Message:    def.Message,
		Suggestion: def.Suggestion,
		Retryable:  def.Retryable,
	}
}

type tokKind int

const (
	tokLBrace tokKind = iota
	tokRBrace
	tokLParen
	tokRParen
	tokColon
	tokIdent
	tokInt
	tokOther
)

type token struct {
	kind tokKind
	val  string
}

func tokenize(src string) []token {
	var out []token
	n := len(src)
	for i := 0; i < n; {
		ch := src[i]
		// Skip whitespace and commas.
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == ',' {
			i++
			continue
		}
		// Skip line comments.
		if ch == '#' {
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		// Skip string literals (including block strings).
		if ch == '"' {
			if i+2 < n && src[i+1] == '"' && src[i+2] == '"' {
				i += 3
				for i+2 < n && !(src[i] == '"' && src[i+1] == '"' && src[i+2] == '"') {
					i++
				}
				i += 3
				continue
			}
			i++
			for i < n && src[i] != '"' {
				if src[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				i++
			}
			i++
			continue
		}
		switch ch {
		case '{':
			out = append(out, token{kind: tokLBrace})
			i++
		case '}':
			out = append(out, token{kind: tokRBrace})
			i++
		case '(':
			out = append(out, token{kind: tokLParen})
			i++
		case ')':
			out = append(out, token{kind: tokRParen})
			i++
		case ':':
			out = append(out, token{kind: tokColon})
			i++
		default:
			r := rune(ch)
			if unicode.IsLetter(r) || ch == '_' {
				start := i
				for i < n && (unicode.IsLetter(rune(src[i])) || unicode.IsDigit(rune(src[i])) || src[i] == '_') {
					i++
				}
				out = append(out, token{kind: tokIdent, val: src[start:i]})
			} else if unicode.IsDigit(r) || ch == '-' {
				start := i
				i++
				for i < n && unicode.IsDigit(rune(src[i])) {
					i++
				}
				out = append(out, token{kind: tokInt, val: src[start:i]})
			} else {
				out = append(out, token{kind: tokOther, val: string(ch)})
				i++
			}
		}
	}
	return out
}

func isKeyword(ident string) bool {
	switch ident {
	case "query", "mutation", "subscription", "fragment", "on", "true", "false", "null":
		return true
	default:
		return false
	}
}
