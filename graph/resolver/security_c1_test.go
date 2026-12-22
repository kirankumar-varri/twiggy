package resolver

import (
	"context"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/approval"
	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/commerce"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	twiggygql "github.com/kirankumar-varri/twiggy/internal/graphql"
)

func TestC1_GraphQLPATScopesSessionOnlyAndTTL(t *testing.T) {
	store := commerce.NewMemoryStore()
	store.UpsertRestaurant(domain.Restaurant{
		ID: "R001", Name: "Spice Hub", City: "Bengaluru", Cuisine: "South Indian",
		UntrustedDescription: "Fresh dosa", Lat: 12.97, Lng: 77.59, Rating: 4.5, OpenHours: "10-23", IsOpen: true, PriceBand: 2,
	})
	store.UpsertDish(domain.Dish{
		ID: "D0001", RestaurantID: "R001", Name: "Masala Dosa",
		VegType: domain.VegTypeVeg, JainFriendly: true, SpiceLevel: 2,
		Allergens: []string{}, AllergenStatus: domain.AllergenStatusVerified, PricePaise: 20000, PrepMinutes: 10, Rating: 4.5,
	})
	authStore := auth.NewMemoryStore(auth.NewArgon2Hasher(), store)
	authStore.SetUserCreatedHook(func(u domain.User) { store.UpsertUser(u) })
	approvals := approval.NewService(store)
	engine := commerce.NewEngine(store, approvals, 1.0)
	h := NewExecutableHandler(engine, MemoryAuthAdapter{Store: authStore}, authStore, twiggygql.DefaultGuardConfig())

	// Create normal interactive session and onboard user.
	su := execGQL(t, h, "", `mutation($e:String!,$p:String!,$n:String!,$c:String!) { signUp(email:$e,password:$p,name:$n,city:$c) { token user { id } } }`, map[string]any{
		"e": "c1@example.com", "p": "strong-c1-pass", "n": "C1 User", "c": "Bengaluru",
	})
	sesTok := su["data"].(map[string]any)["signUp"].(map[string]any)["token"].(string)
	execGQL(t, h, sesTok, `mutation { updateProfile(input: { allergens: [] }) { id allergenProfileCompleted } }`, nil)

	// Mint a read-only PAT via interactive session; verify it expires after DefaultPATTTL (not immortal).
	now := time.Now().UTC()
	authStore.SetClock(func() time.Time { return now })
	patRes := execGQL(t, h, sesTok, `mutation { createPersonalAccessToken(name:"ro", scopes:["catalog:read"]) { token { id scopes } secret } }`, nil)
	patObj := patRes["data"].(map[string]any)["createPersonalAccessToken"].(map[string]any)
	roPAT := patObj["secret"].(string)
	authStore.SetClock(func() time.Time { return now.Add(91 * 24 * time.Hour) })
	if _, err := authStore.Authenticate(context.Background(), roPAT); err == nil {
		t.Fatal("expected PAT to expire within 90 days, but it remained valid at day 91")
	}
	authStore.SetClock(func() time.Time { return now })

	assertForbidden := func(label string, res map[string]any) {
		t.Helper()
		errs, ok := res["errors"].([]any)
		if !ok || len(errs) == 0 {
			t.Fatalf("%s: expected FORBIDDEN error, got %+v", label, res)
		}
		ext := errs[0].(map[string]any)["extensions"].(map[string]any)
		if ext["code"] != string(domain.ErrForbidden) {
			t.Fatalf("%s: expected FORBIDDEN, got %+v", label, ext)
		}
	}

	// Read-only PAT can browse catalog...
	searchRes := execGQL(t, h, roPAT, `query { searchRestaurants(input:{limit:5}) { id } }`, nil)
	if errs, _ := searchRes["errors"].([]any); len(errs) > 0 {
		t.Fatalf("read-only PAT should be allowed to searchRestaurants, got %+v", searchRes)
	}

	// ...but MUST NOT mint PATs, change approval mode, edit profile/addresses, add to cart, preview, approve, place, or cancel.
	assertForbidden("PAT createPersonalAccessToken", execGQL(t, h, roPAT, `mutation { createPersonalAccessToken(name:"esc", scopes:["order:place"]) { secret } }`, nil))
	assertForbidden("PAT setApprovalMode", execGQL(t, h, roPAT, `mutation { setApprovalMode(mode:PREVIEW_ID_ONLY) { approvalMode } }`, nil))
	assertForbidden("PAT updateProfile", execGQL(t, h, roPAT, `mutation { updateProfile(input:{city:"Pune"}) { id } }`, nil))
	assertForbidden("PAT upsertAddress", execGQL(t, h, roPAT, `mutation { upsertAddress(input:{label:"X",line1:"1 St",city:"Pune"}) { id } }`, nil))
	assertForbidden("PAT personalAccessTokens", execGQL(t, h, roPAT, `query { personalAccessTokens { id } }`, nil))
	assertForbidden("PAT addToCart", execGQL(t, h, roPAT, `mutation { addToCart(dishId:"D0001", quantity:1) { __typename } }`, nil))
	assertForbidden("PAT previewOrder", execGQL(t, h, roPAT, `mutation { previewOrder { __typename } }`, nil))
	assertForbidden("PAT approveOrder", execGQL(t, h, roPAT, `mutation { approveOrder(confirmationId:"conf_x") { __typename } }`, nil))
	assertForbidden("PAT placeOrder", execGQL(t, h, roPAT, `mutation { placeOrder(confirmationId:"conf_x") { __typename } }`, nil))
	assertForbidden("PAT cancelOrder", execGQL(t, h, roPAT, `mutation { cancelOrder(orderId:"ord_x") { __typename } }`, nil))

	// Eval token MUST NOT call app-only mutations either.
	_, evalTok, _, err := authStore.CreateEvalPrincipal(domain.User{
		Diet: domain.DietVeg, City: "Bengaluru", ApprovalMode: auth.ApprovalModeExplicitApp,
	}, 30*time.Minute, 10)
	if err != nil {
		t.Fatalf("create eval token: %v", err)
	}
	assertForbidden("EVAL setApprovalMode", execGQL(t, h, evalTok, `mutation { setApprovalMode(mode:PREVIEW_ID_ONLY) { approvalMode } }`, nil))
	assertForbidden("EVAL approveOrder", execGQL(t, h, evalTok, `mutation { approveOrder(confirmationId:"conf_x") { __typename } }`, nil))
	assertForbidden("EVAL createPersonalAccessToken", execGQL(t, h, evalTok, `mutation { createPersonalAccessToken(name:"e", scopes:["catalog:read"]) { secret } }`, nil))

	// Interactive app session still approves & places cleanly.
	execGQL(t, h, sesTok, `mutation { addToCart(dishId:"D0001", quantity:1) { __typename } }`, nil)
	prevRes := execGQL(t, h, sesTok, `mutation { previewOrder { __typename ... on OrderPreview { confirmationId state } } }`, nil)
	confID := prevRes["data"].(map[string]any)["previewOrder"].(map[string]any)["confirmationId"].(string)
	appRes := execGQL(t, h, sesTok, `mutation($id:ID!) { approveOrder(confirmationId:$id) { __typename ... on OrderPreview { state } } }`, map[string]any{"id": confID})
	if appRes["data"].(map[string]any)["approveOrder"].(map[string]any)["state"] != "APPROVED" {
		t.Fatalf("interactive session approveOrder failed: %+v", appRes)
	}
}
