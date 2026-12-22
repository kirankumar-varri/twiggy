package resolver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kirankumar-varri/twiggy/internal/approval"
	"github.com/kirankumar-varri/twiggy/internal/auth"
	"github.com/kirankumar-varri/twiggy/internal/commerce"
	"github.com/kirankumar-varri/twiggy/internal/domain"
	twiggygql "github.com/kirankumar-varri/twiggy/internal/graphql"
)

func execGQL(t *testing.T, h http.Handler, token, query string, vars map[string]any) map[string]any {
	t.Helper()
	payload := map[string]any{"query": query}
	if vars != nil {
		payload["variables"] = vars
	}
	b, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/graphql", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	var out map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode graphql response failed (status=%d body=%s): %v", rr.Code, rr.Body.String(), err)
	}
	return out
}

func TestGraphQLResolverEndToEndAndGuards(t *testing.T) {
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

	// 1. @auth blocks unauthenticated query with UNAUTHENTICATED.
	unauth := execGQL(t, h, "", `query { me { id } }`, nil)
	errs, _ := unauth["errors"].([]any)
	if len(errs) == 0 {
		t.Fatalf("expected UNAUTHENTICATED error, got %+v", unauth)
	}
	ext := errs[0].(map[string]any)["extensions"].(map[string]any)
	if ext["code"] != string(domain.ErrUnauthenticated) {
		t.Fatalf("expected UNAUTHENTICATED code, got %+v", ext)
	}

	// 2. Depth guard rejects deeply nested query.
	deep := execGQL(t, h, "", `query { a { b { c { d { e { f { g { h { i } } } } } } } } }`, nil)
	deepErrs, _ := deep["errors"].([]any)
	if len(deepErrs) == 0 || !strings.Contains(deepErrs[0].(map[string]any)["message"].(string), "depth") {
		t.Fatalf("expected depth guard rejection, got %+v", deep)
	}

	// 3. SignUp -> verify allergen profile gate -> updateProfile([]) -> AddToCart -> Preview -> Approve -> Place -> Order -> SignOut.
	su := execGQL(t, h, "", `mutation($e:String!,$p:String!,$n:String!,$c:String!) { signUp(email:$e,password:$p,name:$n,city:$c) { token user { id allergenProfileCompleted } } }`, map[string]any{
		"e": "gql@example.com", "p": "strong-gql-pass", "n": "GQL User", "c": "Bengaluru",
	})
	suData := su["data"].(map[string]any)["signUp"].(map[string]any)
	tok := suData["token"].(string)
	if suData["user"].(map[string]any)["allergenProfileCompleted"] != false {
		t.Fatalf("expected allergenProfileCompleted=false after signUp, got %+v", suData["user"])
	}

	blockedCart := execGQL(t, h, tok, `mutation { addToCart(dishId:"D0001", quantity:1) { __typename ... on PolicyViolation { code message } } }`, nil)
	pv := blockedCart["data"].(map[string]any)["addToCart"].(map[string]any)
	if pv["__typename"] != "PolicyViolation" || pv["code"] != string(domain.ErrAllergenUnverified) {
		t.Fatalf("expected ALLERGEN_UNVERIFIED PolicyViolation before allergen profile save, got %+v", blockedCart)
	}

	upd := execGQL(t, h, tok, `mutation { updateProfile(input: { allergens: [] }) { id allergens allergenProfileCompleted } }`, nil)
	updUser := upd["data"].(map[string]any)["updateProfile"].(map[string]any)
	if updUser["allergenProfileCompleted"] != true {
		t.Fatalf("expected allergenProfileCompleted=true after saving empty allergens, got %+v", updUser)
	}

	cartRes := execGQL(t, h, tok, `mutation { addToCart(dishId:"D0001", quantity:1) { __typename ... on Cart { id revision pricing { payableTotalPaise } } } }`, nil)
	if cartRes["data"].(map[string]any)["addToCart"].(map[string]any)["__typename"] != "Cart" {
		t.Fatalf("expected Cart union result, got %+v", cartRes)
	}

	prevRes := execGQL(t, h, tok, `mutation { previewOrder { __typename ... on OrderPreview { confirmationId state } } }`, nil)
	confID := prevRes["data"].(map[string]any)["previewOrder"].(map[string]any)["confirmationId"].(string)

	appRes := execGQL(t, h, tok, `mutation($id:ID!) { approveOrder(confirmationId:$id) { __typename ... on OrderPreview { state } } }`, map[string]any{"id": confID})
	if appRes["data"].(map[string]any)["approveOrder"].(map[string]any)["state"] != "APPROVED" {
		t.Fatalf("expected APPROVED, got %+v", appRes)
	}

	placeRes := execGQL(t, h, tok, `mutation($id:ID!) { placeOrder(confirmationId:$id) { __typename ... on Order { id status } } }`, map[string]any{"id": confID})
	ordID := placeRes["data"].(map[string]any)["placeOrder"].(map[string]any)["id"].(string)

	orderRes := execGQL(t, h, tok, `query($id:ID!) { order(id:$id) { id status } }`, map[string]any{"id": ordID})
	if orderRes["data"].(map[string]any)["order"].(map[string]any)["status"] != "PLACED" {
		t.Fatalf("expected PLACED order, got %+v", orderRes)
	}

	soRes := execGQL(t, h, tok, `mutation { signOut }`, nil)
	if soRes["data"].(map[string]any)["signOut"] != true {
		t.Fatalf("expected signOut=true, got %+v", soRes)
	}
	afterSO := execGQL(t, h, tok, `query { me { id } }`, nil)
	if len(afterSO["errors"].([]any)) == 0 {
		t.Fatalf("expected signed-out token to be rejected, got %+v", afterSO)
	}
}
