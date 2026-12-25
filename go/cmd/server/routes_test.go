package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/wilddog64/shopping-cart-order/internal/auth"
	"github.com/wilddog64/shopping-cart-order/internal/checkout"
	"github.com/wilddog64/shopping-cart-order/internal/events"
	"github.com/wilddog64/shopping-cart-order/internal/httpx"
	"github.com/wilddog64/shopping-cart-order/internal/order"
	"go.uber.org/zap"
)

type fakeStore struct{ orders map[uuid.UUID]order.Order }

func (s *fakeStore) Create(_ context.Context, o *order.Order) error {
	s.orders[o.ID] = *o
	return nil
}

func (s *fakeStore) Get(_ context.Context, id uuid.UUID) (*order.Order, error) {
	o, ok := s.orders[id]
	if !ok {
		return nil, order.ErrOrderNotFound
	}
	return &o, nil
}

func (s *fakeStore) ListByCustomer(_ context.Context, customerID string) ([]*order.Order, error) {
	var found []*order.Order
	for _, o := range s.orders {
		if o.CustomerID == customerID {
			found = append(found, &o)
		}
	}
	return found, nil
}

func (s *fakeStore) Update(_ context.Context, o *order.Order) error {
	s.orders[o.ID] = *o
	return nil
}

func (s *fakeStore) Close() {}

func (s *fakeStore) Ping(context.Context) error { return nil }

type fakePublisher struct{ sent []events.Envelope }

func (p *fakePublisher) Publish(_ context.Context, e events.Envelope) error {
	p.sent = append(p.sent, e)
	return nil
}

type server struct {
	router    *gin.Engine
	store     *fakeStore
	publisher *fakePublisher
	mine      uuid.UUID
	theirs    uuid.UUID
	token     string
}

func signIn(t *testing.T, subject string) (issuer, token string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	keys := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"keys":[{"kty":"RSA","use":"sig","alg":"RS256","kid":"k","n":%q,"e":%q}]}`,
			encode(key.N.Bytes()), encode(big.NewInt(int64(key.E)).Bytes()))
	}))
	t.Cleanup(keys.Close)
	unsigned := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": keys.URL, "sub": subject, "exp": time.Now().Add(time.Hour).Unix()})
	unsigned.Header["kid"] = "k"
	if token, err = unsigned.SignedString(key); err != nil {
		t.Fatal(err)
	}
	return keys.URL, token
}

func newServer(t *testing.T, customer string) *server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	s := &server{router: gin.New(), store: &fakeStore{orders: map[uuid.UUID]order.Order{}}, publisher: &fakePublisher{}}
	for owner, id := range map[string]*uuid.UUID{"customer-a": &s.mine, "customer-b": &s.theirs} {
		o := order.NewOrder(owner, "USD")
		o.ID = uuid.New()
		*id = o.ID
		if err := s.store.Create(t.Context(), o); err != nil {
			t.Fatal(err)
		}
	}
	service := order.NewService(s.store, s.publisher, zap.NewNop())
	issuer, token := signIn(t, customer)
	s.token = token
	registerOrderRoutes(s.router, order.NewHandler(service, zap.NewNop()), checkout.NewHandler(service, nil, nil, "test", zap.NewNop()),
		httpx.NewRateLimiter(1000, 1000).Middleware(), httpx.AuthMiddleware(auth.NewJWTValidator(issuer, "", "", zap.NewNop()), zap.NewNop()))
	return s
}

func (s *server) call(method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/orders"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if s.token != "" {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	req.Header.Set("X-User-ID", "someone-in-a-header")
	rec := httptest.NewRecorder()
	s.router.ServeHTTP(rec, req)
	return rec
}

func (s *server) unchanged(t *testing.T, id uuid.UUID) {
	t.Helper()
	if got := s.store.orders[id].Status; got != order.OrderStatusPending {
		t.Errorf("order status = %s, want %s", got, order.OrderStatusPending)
	}
	if len(s.publisher.sent) != 0 {
		t.Errorf("published %d events, want none", len(s.publisher.sent))
	}
}

func TestOrderRoutesAreExactlyThese(t *testing.T) {
	want := []string{
		"GET /api/orders",
		"GET /api/orders/:orderId",
		"POST /api/orders/:orderId/cancel",
		"POST /api/orders/checkout",
	}
	var got []string
	for _, r := range newServer(t, "customer-a").router.Routes() {
		got = append(got, r.Method+" "+r.Path)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("routes = %v, want %v", got, want)
	}
}

func TestStatusCannotBeSetOverHTTP(t *testing.T) {
	for _, method := range []string{http.MethodPatch, http.MethodPut, http.MethodPost} {
		s := newServer(t, "customer-a")
		for _, id := range []uuid.UUID{s.mine, s.theirs} {
			if rec := s.call(method, "/"+id.String()+"/status", `{"status":"PAID","paymentId":"x"}`); rec.Code != http.StatusNotFound {
				t.Errorf("%s status = %d, want 404", method, rec.Code)
			}
			s.unchanged(t, id)
		}
	}
}

func TestOrderCannotBeCreatedWithoutCheckout(t *testing.T) {
	s := newServer(t, "customer-a")
	rec := s.call(http.MethodPost, "", `{"customerId":"customer-b","currency":"USD","items":[{"productId":"p","productName":"n","quantity":1,"unitPrice":0.01}]}`)
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
	if len(s.store.orders) != 2 || len(s.publisher.sent) != 0 {
		t.Errorf("orders = %d, events = %d, want 2 and 0", len(s.store.orders), len(s.publisher.sent))
	}
}

func TestCustomerReachesOnlyOwnOrders(t *testing.T) {
	s := newServer(t, "customer-a")
	missing := "/" + uuid.NewString()
	for _, c := range []struct{ method, suffix, body string }{
		{http.MethodGet, "", ""},
		{http.MethodPost, "/cancel", `{"reason":"changed my mind"}`},
	} {
		theirs := s.call(c.method, "/"+s.theirs.String()+c.suffix, c.body)
		if theirs.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d, want 404", c.method, c.suffix, theirs.Code)
		}
		if none := s.call(c.method, missing+c.suffix, c.body); none.Code != theirs.Code || none.Body.String() != theirs.Body.String() {
			t.Errorf("%s %s answers differ: %q and %q", c.method, c.suffix, theirs.Body, none.Body)
		}
		s.unchanged(t, s.theirs)
	}
	if rec := s.call(http.MethodGet, "/"+s.mine.String(), ""); rec.Code != http.StatusOK {
		t.Errorf("own order = %d, want 200", rec.Code)
	}
	if rec := s.call(http.MethodGet, "", ""); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), s.theirs.String()) || !strings.Contains(rec.Body.String(), s.mine.String()) {
		t.Errorf("list = %d %s", rec.Code, rec.Body)
	}
}

func TestOwnerCancelsAndIsRecorded(t *testing.T) {
	s := newServer(t, "customer-a")
	if rec := s.call(http.MethodPost, "/"+s.mine.String()+"/cancel", `{"reason":"changed my mind"}`); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body)
	}
	if got := s.store.orders[s.mine].Status; got != order.OrderStatusCancelled {
		t.Errorf("order status = %s", got)
	}
	if len(s.publisher.sent) != 1 {
		t.Fatalf("events = %d, want 1", len(s.publisher.sent))
	}
	sent, err := json.Marshal(s.publisher.sent[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sent), `"cancelledBy":"customer-a"`) || strings.Contains(string(sent), "someone-in-a-header") {
		t.Errorf("event does not name the customer: %s", sent)
	}
}

func TestEveryRouteNeedsASignedInCustomer(t *testing.T) {
	noSubject := newServer(t, "")
	noToken := newServer(t, "customer-a")
	noToken.token = ""
	for name, s := range map[string]*server{"no subject": noSubject, "no token": noToken} {
		for _, route := range s.router.Routes() {
			path := strings.TrimPrefix(strings.Replace(route.Path, ":orderId", s.mine.String(), 1), "/api/orders")
			if rec := s.call(route.Method, path, `{"reason":"x"}`); rec.Code != http.StatusUnauthorized {
				t.Errorf("%s: %s %s = %d, want 401", name, route.Method, route.Path, rec.Code)
			}
		}
		s.unchanged(t, s.mine)
	}
}
