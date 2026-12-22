package policy

import (
	"regexp"
	"sort"
	"strings"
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

// normalizeSpellings collapses simple separator evasions (e.g., "p.e.a.n.u.t" or "moong-phali").
func normalizeSpellings(text string) string {
	s := strings.ToLower(text)
	s = strings.ReplaceAll(s, "_", " ")
	s = strings.ReplaceAll(s, "-", " ")
	// Strip zero-width characters commonly used to evade keyword filters.
	replacer := strings.NewReplacer(
		"\u200b", "",
		"\u200c", "",
		"\u200d", "",
		"\ufeff", "",
	)
	return replacer.Replace(s)
}
