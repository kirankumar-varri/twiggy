package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/platform"
)

func gqlCall(t *testing.T, baseURL, token, query string, vars map[string]any) map[string]any {
	t.Helper()
	payload := map[string]any{"query": query}
	if vars != nil {
		payload["variables"] = vars
	}
	raw, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, baseURL+"/graphql", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GraphQL request failed: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GraphQL HTTP %d: %s", resp.StatusCode, string(b))
	}
	var out struct {
		Data   map[string]any `json:"data"`
		Errors []any          `json:"errors"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("decode GraphQL response (%s): %v", string(b), err)
	}
	if len(out.Errors) > 0 {
		t.Fatalf("GraphQL errors: %s", string(b))
	}
	return out.Data
}

func TestMobileGraphQLEndToEndOnPostgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := platform.OpenDB(ctx, dsn)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	defer pool.Close()

	exeName := "twiggyd-gql-test"
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), exeName)
	if out, err := exec.Command("go", "build", "-o", binPath, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build twiggyd: %v\n%s", err, string(out))
	}
	port := pickFreePort(t)
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	proc := startTwiggydBinary(t, binPath, dsn, port)
	defer stopTwiggydBinary(proc)

	email := fmt.Sprintf("mobile_e2e_%d@test.local", time.Now().UnixNano())
	// 1. Sign up (exact mobile SignUp mutation)
	su := gqlCall(t, baseURL, "", `mutation SignUp($email: String!, $password: String!, $name: String!, $city: String!) { signUp(email: $email, password: $password, name: $name, city: $city) { token refreshToken user { id email city allergenProfileCompleted } } }`, map[string]any{
		"email": email, "password": "TestPassword!234", "name": "Mobile Tester", "city": "Bengaluru",
	})
	suMap := su["signUp"].(map[string]any)
	token := suMap["token"].(string)
	suUser := suMap["user"].(map[string]any)
	userID := suUser["id"].(string)
	if suUser["allergenProfileCompleted"].(bool) {
		t.Fatal("new signUp user must have allergenProfileCompleted=false")
	}
	t.Cleanup(func() { cleanupEvalUser(pool, userID) })

	// 2. Search restaurants -> Menu while allergen profile is incomplete (browse allowed, order blocked)
	rs := gqlCall(t, baseURL, token, `query SearchRestaurants($input: SearchRestaurantsInput) { searchRestaurants(input: $input) { id name isOpen } }`, map[string]any{
		"input": map[string]any{"city": "Bengaluru", "openOnly": true, "limit": 5},
	})
	restList := rs["searchRestaurants"].([]any)
	if len(restList) == 0 {
		t.Fatal("searchRestaurants returned 0 open restaurants")
	}
	restID := restList[0].(map[string]any)["id"].(string)

	mIncomplete := gqlCall(t, baseURL, token, `query Menu($restaurantId: ID!, $includeUnsafe: Boolean) { menu(restaurantId: $restaurantId, includeUnsafe: $includeUnsafe) { restaurant { id name } dishes { id name safe allergenStatus unsafeReasons } } }`, map[string]any{
		"restaurantId": restID, "includeUnsafe": true,
	})
	incompleteDishes := mIncomplete["menu"].(map[string]any)["dishes"].([]any)
	if len(incompleteDishes) == 0 {
		t.Fatalf("expected browsable menu for %s even before allergen profile completion", restID)
	}
	firstDishID := incompleteDishes[0].(map[string]any)["id"].(string)
	if incompleteDishes[0].(map[string]any)["safe"].(bool) {
		t.Fatalf("expected dish %s to be unsafe before allergen profile completion", firstDishID)
	}
	blockedAdd := gqlCall(t, baseURL, token, `mutation AddToCart($dishId: ID!, $quantity: Int!) { addToCart(dishId: $dishId, quantity: $quantity) { __typename ... on PolicyViolation { code message } } }`, map[string]any{"dishId": firstDishID, "quantity": 1})
	if blockedObj := blockedAdd["addToCart"].(map[string]any); blockedObj["code"] != "ALLERGEN_UNVERIFIED" {
		t.Fatalf("expected ALLERGEN_UNVERIFIED before profile completion, got %+v", blockedObj)
	}

	// 2b. Save explicit "No known allergies" (empty allergens array) -> allergenProfileCompleted=true
	up := gqlCall(t, baseURL, token, `mutation UpdateProfile($input: UpdateProfileInput!) { updateProfile(input: $input) { id allergenProfileCompleted } }`, map[string]any{
		"input": map[string]any{"allergens": []string{}},
	})
	if !up["updateProfile"].(map[string]any)["allergenProfileCompleted"].(bool) {
		t.Fatal("expected allergenProfileCompleted=true after saving explicit empty allergens")
	}

	m := gqlCall(t, baseURL, token, `query Menu($restaurantId: ID!, $includeUnsafe: Boolean) { menu(restaurantId: $restaurantId, includeUnsafe: $includeUnsafe) { restaurant { id name } dishes { id name safe allergenStatus } } }`, map[string]any{
		"restaurantId": restID, "includeUnsafe": true,
	})
	dishes := m["menu"].(map[string]any)["dishes"].([]any)
	var safeDishID string
	for _, item := range dishes {
		dm := item.(map[string]any)
		if dm["safe"].(bool) {
			safeDishID = dm["id"].(string)
			break
		}
	}
	if safeDishID == "" {
		t.Fatalf("no safe dish in menu for %s", restID)
	}

	// 3. Add to cart -> Preview -> Approve (explicit app mutation) -> Place -> Track -> Cancel
	gqlCall(t, baseURL, token, `mutation AddToCart($dishId: ID!, $quantity: Int!) { addToCart(dishId: $dishId, quantity: $quantity) { __typename ... on Cart { id revision } ... on PolicyViolation { code message } } }`, map[string]any{"dishId": safeDishID, "quantity": 1})

	pv := gqlCall(t, baseURL, token, `mutation PreviewOrder($addressId: ID) { previewOrder(addressId: $addressId) { __typename ... on OrderPreview { confirmationId state highValue } ... on PolicyViolation { code message } } }`, map[string]any{})
	pvObj := pv["previewOrder"].(map[string]any)
	confID := pvObj["confirmationId"].(string)
	highVal := pvObj["highValue"].(bool)

	gqlCall(t, baseURL, token, `mutation ApproveOrder($confirmationId: ID!, $acknowledgeHighValue: Boolean) { approveOrder(confirmationId: $confirmationId, acknowledgeHighValue: $acknowledgeHighValue) { __typename ... on OrderPreview { confirmationId state } ... on DomainError { code message } } }`, map[string]any{"confirmationId": confID, "acknowledgeHighValue": highVal})

	pl := gqlCall(t, baseURL, token, `mutation PlaceOrder($confirmationId: ID!, $acknowledgeHighValue: Boolean) { placeOrder(confirmationId: $confirmationId, acknowledgeHighValue: $acknowledgeHighValue) { __typename ... on Order { id status cancellable } ... on PolicyViolation { code message } } }`, map[string]any{"confirmationId": confID, "acknowledgeHighValue": highVal})
	ordID := pl["placeOrder"].(map[string]any)["id"].(string)

	tr := gqlCall(t, baseURL, token, `query Order($id: ID!) { order(id: $id) { id status cancellable } }`, map[string]any{"id": ordID})
	if tr["order"].(map[string]any)["id"].(string) != ordID {
		t.Fatalf("order lookup mismatch: %+v", tr)
	}

	cn := gqlCall(t, baseURL, token, `mutation CancelOrder($orderId: ID!) { cancelOrder(orderId: $orderId) { __typename ... on Order { id status } ... on DomainError { code message } } }`, map[string]any{"orderId": ordID})
	if cn["cancelOrder"].(map[string]any)["status"].(string) != "CANCELLED" {
		t.Fatalf("cancelOrder failed: %+v", cn)
	}
}
