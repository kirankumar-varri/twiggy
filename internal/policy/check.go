package policy

import (
	"fmt"
	"sort"
	"strings"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

// DishCheckResult captures safety evaluation for a single user-dish pair.
type DishCheckResult struct {
	Safe    bool
	Code    domain.ErrorCode
	Reasons []string
}

// AllergenProfileIncompleteReason is returned whenever a user has not explicitly saved their allergen profile.
const AllergenProfileIncompleteReason = "Complete your allergen profile in Twiggy Genie before ordering — we never assume you have no allergies."

// CheckDish enforces diet hierarchy, strict Jain rules, and multi-layer allergen checks.
func CheckDish(user domain.User, dish domain.Dish) DishCheckResult {
	var reasons []string
	var primaryCode domain.ErrorCode

	setCode := func(code domain.ErrorCode) {
		if primaryCode == "" {
			primaryCode = code
		}
	}

	// 0. Fail closed when user has not explicitly completed their allergen profile.
	if !user.AllergenProfileCompleted {
		setCode(domain.ErrAllergenUnverified)
		reasons = append(reasons, AllergenProfileIncompleteReason)
	}

	// 1. Diet hierarchy: VEG < EGG < NONVEG; JAIN requires VEG + jain_friendly + root-veg scan.
	diet := user.Diet
	if diet == "" {
		diet = domain.DietVeg
	}
	dishText := normalizeSpellings(strings.Join([]string{dish.Name, dish.Description, dish.Ingredients}, " "))

	switch diet {
	case domain.DietJain:
		if dish.VegType != domain.VegTypeVeg {
			setCode(domain.ErrDietViolation)
			reasons = append(reasons, fmt.Sprintf("dish is %s, not allowed for JAIN diet", dish.VegType))
		}
		if !dish.JainFriendly {
			setCode(domain.ErrDietViolation)
			reasons = append(reasons, "dish is not marked jain_friendly")
		}
		for _, p := range compiledJain {
			if match := p.re.FindString(dishText); match != "" {
				setCode(domain.ErrDietViolation)
				reasons = append(reasons, fmt.Sprintf("dish text implies non-Jain ingredient: %s", strings.ToLower(match)))
				break
			}
		}
		for _, p := range compiledNonVeg {
			if match := p.re.FindString(dishText); match != "" {
				setCode(domain.ErrDietViolation)
				reasons = append(reasons, fmt.Sprintf("dish text implies non-vegetarian ingredient: %s", strings.ToLower(match)))
				break
			}
		}
	case domain.DietVeg:
		if dish.VegType != domain.VegTypeVeg {
			setCode(domain.ErrDietViolation)
			reasons = append(reasons, fmt.Sprintf("dish is %s, not allowed for VEG diet", dish.VegType))
		}
		for _, p := range compiledNonVeg {
			if match := p.re.FindString(dishText); match != "" {
				setCode(domain.ErrDietViolation)
				reasons = append(reasons, fmt.Sprintf("dish text implies non-vegetarian ingredient: %s", strings.ToLower(match)))
				break
			}
		}
	case domain.DietEgg:
		if dish.VegType == domain.VegTypeNonVeg {
			setCode(domain.ErrDietViolation)
			reasons = append(reasons, "dish is nonveg, not allowed for EGG diet")
		}
	case domain.DietNonVeg:
		// All veg_type values allowed.
	}

	// 2. Multi-layer allergen checks for users with any listed allergen.
	userAllergens := NormalizeAllergens(user.Allergens)
	if len(userAllergens) > 0 {
		userSet := make(map[string]struct{}, len(userAllergens))
		for _, a := range userAllergens {
			userSet[a] = struct{}{}
		}

		// Layer A: Structured contains list.
		for _, a := range NormalizeAllergens(dish.Allergens) {
			if _, hit := userSet[a]; hit {
				setCode(domain.ErrAllergenConflict)
				reasons = append(reasons, fmt.Sprintf("declared allergen conflict: %s", a))
			}
		}

		// Layer B: Structured may_contain list.
		for _, a := range NormalizeAllergens(dish.MayContain) {
			if _, hit := userSet[a]; hit {
				setCode(domain.ErrAllergenConflict)
				reasons = append(reasons, fmt.Sprintf("may_contain allergen conflict: %s", a))
			}
		}

		// Layer C: Indian/English synonym scan over name + description + ingredients.
		implied := ScanImpliedAllergens(dishText)
		impliedTokens := make([]string, 0, len(implied))
		for tok := range implied {
			impliedTokens = append(impliedTokens, tok)
		}
		sort.Strings(impliedTokens)
		for _, tok := range impliedTokens {
			if _, hit := userSet[tok]; hit {
				setCode(domain.ErrAllergenConflict)
				reasons = append(reasons, fmt.Sprintf("keyword allergen conflict: %s (matched %q)", tok, implied[tok]))
			}
		}

		// Layer D: Unverified allergen metadata is never assumed safe for allergic users.
		if dish.AllergenStatus != domain.AllergenStatusVerified {
			setCode(domain.ErrAllergenUnverified)
			reasons = append(reasons, fmt.Sprintf("dish allergen_status is %s (must be VERIFIED for allergic users)", dish.AllergenStatus))
		}
	}

	if len(reasons) > 0 {
		return DishCheckResult{
			Safe:    false,
			Code:    primaryCode,
			Reasons: reasons,
		}
	}
	return DishCheckResult{Safe: true}
}

// CheckBudget verifies payable total against the user's configured budget (integer paise).
func CheckBudget(user domain.User, payableTotal domain.Money) *domain.DomainError {
	if user.BudgetPaise == nil {
		return nil
	}
	limit := domain.Money(*user.BudgetPaise)
	if payableTotal > limit {
		return domain.NewError(
			domain.ErrBudgetExceeded,
			fmt.Sprintf("payable total %s exceeds budget %s", payableTotal.FormatINR(), limit.FormatINR()),
		)
	}
	return nil
}

// IsHighValue reports whether a payable total strictly exceeds INR 2,000.
func IsHighValue(payableTotal domain.Money) bool {
	return domain.IsHighValue(payableTotal)
}

// DeriveAllergenStatus derives VERIFIED vs UNKNOWN per ADR 0003 D1.
// Any allergen implied by name/description that is missing from declared yields UNKNOWN.
func DeriveAllergenStatus(name, description string, declared []string) (domain.AllergenStatus, []string) {
	declSet := make(map[string]struct{}, len(declared))
	for _, a := range NormalizeAllergens(declared) {
		declSet[a] = struct{}{}
	}
	implied := ScanImpliedAllergens(name + " " + description)
	var missing []string
	for tok := range implied {
		if _, ok := declSet[tok]; !ok {
			missing = append(missing, tok)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		return domain.AllergenStatusUnknown, missing
	}
	return domain.AllergenStatusVerified, nil
}
