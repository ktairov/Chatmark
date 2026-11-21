package chatgptauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"chatmark/internal/conversation"
	"github.com/coreos/go-oidc/v3/oidc"
)

const (
	issuer       = "https://auth.openai.com"
	tokenURL     = issuer + "/api/accounts/oauth/token"
	resource     = "https://api.openai.com/v1"
	initialID    = "dynamic_agent_client"
	planScope    = "chatgpt.tokens.use.direct"
	scopes       = "openid profile email offline_access resource.invoke " + planScope
	callbackPath = "/auth/callback"
)

type Session struct {
	Registered, SignedIn, PlanEnabled, Expired bool
	Email                                      string
}

func Status(ctx context.Context, root, id string) (Session, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, account, err := readAccount(ctx, root, id)
	return session(account), err
}

func session(account registration) Session {
	view := Session{Registered: account.ClientID != "", SignedIn: account.Tokens != nil}
	if account.Identity != nil {
		view.Email = account.Identity.Email
	}
	if account.Tokens != nil {
		view.PlanEnabled = slices.Contains(account.Tokens.Scopes, planScope)
		view.Expired = account.Tokens.Expiry <= time.Now().Unix()
	}
	return view
}

func AccessToken(ctx context.Context, root, id string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	_, account, err := readAccount(ctx, root, id)
	if err != nil {
		return "", err
	}
	if account.Tokens == nil || !session(account).PlanEnabled {
		return "", errors.New("Sign in with ChatGPT and authorize plan usage in Providers")
	}
	if account.Tokens.Expiry > time.Now().Unix() {
		return account.Tokens.Access, nil
	}
	f, err := lock(ctx, root, id)
	if err != nil {
		return "", err
	}
	defer f.Close()
	_, account, err = readAccount(ctx, root, id)
	if err != nil {
		return "", err
	}
	if account.Tokens == nil || !session(account).PlanEnabled {
		return "", errors.New("Sign in with ChatGPT and authorize plan usage in Providers")
	}
	original := account.Tokens
	now := time.Now().Unix()
	if original.Expiry > now {
		return original.Access, nil
	}
	if original.Refresh == "" || original.Earliest != nil && *original.Earliest > now {
		return "", errors.New("ChatGPT session expired. Sign in again to continue")
	}
	next, err := tokenExchange(ctx, url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {original.Refresh}, "client_id": {account.ClientID}, "resource": {resource},
	}, original)
	if err != nil {
		return "", err
	}
	if next.IDToken != "" && next.IDToken != original.IDToken {
		id, err := verifiedIdentity(ctx, next.IDToken, account.ClientID, "", account.Identity)
		if err != nil {
			return "", err
		}
		account.Identity = &id
	}
	account.Tokens = &next
	if err := updateAccount(ctx, root, id, func(value *authFile, current registration) error {
		if current.Generation != account.Generation {
			return errors.New("ChatGPT account changed during refresh")
		}
		return value.set(id, account)
	}); err != nil {
		return "", err
	}
	if !session(account).PlanEnabled {
		return "", errors.New("ChatGPT plan usage was not authorized")
	}
	return next.Access, nil
}

func SignOut(ctx context.Context, root, id string) error {
	if !providerID.MatchString(id) {
		return errors.New("Invalid ChatGPT provider ID")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	f, err := lock(ctx, root, id)
	if err != nil {
		return err
	}
	defer f.Close()
	return updateAccount(ctx, root, id, func(value *authFile, account registration) error {
		if account.ClientID == "" {
			return nil
		}
		account.Generation = conversation.ID()
		account.Tokens = nil
		return value.set(id, account)
	})
}

func SignIn(ctx context.Context, root, id string, open func(string) error) (Session, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if !providerID.MatchString(id) {
		return Session{}, errors.New("Save the ChatGPT connection before signing in")
	}
	var host string
	var prior registration
	if err := updateAccount(ctx, root, id, func(value *authFile, current registration) error {
		prior = current
		if value.HostID == "" {
			value.HostID = "urn:uuid:" + conversation.ID()
		}
		host = value.HostID
		return nil
	}); err != nil {
		return Session{}, err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return Session{}, err
	}
	defer listener.Close()
	state, nonce, verifier := secret(), secret(), secret()
	redirect := "http://" + listener.Addr().String() + callbackPath
	digest := sha256.Sum256([]byte(verifier))
	params := url.Values{
		"client_id": {prior.ClientID}, "ext_agent_host_id": {host}, "redirect_uri": {redirect},
		"response_type": {"code"}, "scope": {scopes}, "resource": {resource}, "state": {state}, "nonce": {nonce},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(digest[:])}, "code_challenge_method": {"S256"},
	}
	if prior.ClientID == "" {
		params.Set("client_id", initialID)
		params.Set("agent_name_hint", "Chatmark")
	} else {
		if prior.Tokens != nil && prior.Tokens.IDToken != "" {
			params.Set("id_token_hint", prior.Tokens.IDToken)
		}
		if prior.Identity != nil && prior.Identity.Email != "" {
			params.Set("login_hint", prior.Identity.Email)
		}
		if !session(prior).PlanEnabled {
			params.Set("prompt", "consent")
		}
	}

	type callback struct {
		code, client string
		err          error
	}
	result := make(chan callback, 1)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		query := r.URL.Query()
		if r.Method != http.MethodGet || r.Host != listener.Addr().String() || r.URL.Path != callbackPath ||
			len(query["state"]) != 1 || subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(state)) != 1 {
			http.NotFound(w, r)
			return
		}
		code, client, err := parseCallback(query, prior.ClientID)
		select {
		case result <- callback{code, client, err}:
		default:
		}
		_, _ = io.WriteString(w, "Return to Chatmark to finish signing in.")
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 32 << 10}
	defer server.Close()
	go func() { _ = server.Serve(listener) }()
	if err := open(issuer + "/api/accounts/authorize?" + params.Encode()); err != nil {
		return Session{}, errors.New("Could not open the ChatGPT sign-in page")
	}
	var response callback
	select {
	case <-ctx.Done():
		return Session{}, ctx.Err()
	case response = <-result:
		if response.err != nil {
			return Session{}, response.err
		}
	}
	value, err := tokenExchange(ctx, url.Values{
		"grant_type": {"authorization_code"}, "client_id": {response.client}, "code": {response.code},
		"redirect_uri": {redirect}, "code_verifier": {verifier}, "resource": {resource},
	}, nil)
	if err != nil {
		return Session{}, err
	}
	who, err := verifiedIdentity(ctx, value.IDToken, response.client, nonce, prior.Identity)
	if err != nil {
		return Session{}, err
	}
	next := registration{Generation: conversation.ID(), Identity: &who, ClientID: response.client, HostID: host, Tokens: &value}
	f, err := lock(ctx, root, id)
	if err != nil {
		return Session{}, err
	}
	defer f.Close()
	err = updateAccount(ctx, root, id, func(value *authFile, current registration) error {
		if current.Generation != prior.Generation || current.ClientID != prior.ClientID {
			return errors.New("ChatGPT account changed during sign-in")
		}
		return value.set(id, next)
	})
	return session(next), err
}

func parseCallback(query url.Values, previousClient string) (string, string, error) {
	for _, values := range query {
		if len(values) != 1 {
			return "", "", errors.New("Duplicate ChatGPT callback field")
		}
	}
	if query.Get("error") != "" {
		return "", "", errors.New("ChatGPT sign-in was declined or unavailable")
	}
	code, client := query.Get("code"), query.Get("client_id")
	if previousClient != "" {
		if client != "" && client != previousClient {
			return "", "", errors.New("ChatGPT returned a different OAuth client")
		}
		client = previousClient
	}
	if code == "" || !strings.HasPrefix(client, "oaiapp_") {
		return "", "", errors.New("Incomplete ChatGPT sign-in callback")
	}
	return code, client, nil
}

func secret() string {
	var data [32]byte
	_, _ = rand.Read(data[:]) // crypto/rand.Read fails closed on entropy errors.
	return base64.RawURLEncoding.EncodeToString(data[:])
}

type authTransport struct{ next http.RoundTripper }

func (t authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Hostname() != "auth.openai.com" ||
		req.URL.Port() != "" && req.URL.Port() != "443" || req.URL.User != nil {
		return nil, errors.New("Untrusted OpenAI authentication endpoint")
	}
	return t.next.RoundTrip(req)
}

func client() *http.Client {
	return &http.Client{Transport: authTransport{http.DefaultTransport}, Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func verifiedIdentity(ctx context.Context, token, id, nonce string, previous *identity) (identity, error) {
	failure := errors.New("ChatGPT ID token validation failed")
	ctx = oidc.ClientContext(ctx, client())
	found, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return identity{}, failure
	}
	checked, err := found.Verifier(&oidc.Config{ClientID: id, SupportedSigningAlgs: []string{oidc.RS256, oidc.ES256}}).Verify(ctx, token)
	if err != nil || checked.Subject == "" || nonce != "" && checked.Nonce != nonce {
		return identity{}, failure
	}
	var claims struct {
		Authorized string `json:"azp"`
		Email      string `json:"email"`
		Verified   bool   `json:"email_verified"`
	}
	if checked.Claims(&claims) != nil || claims.Authorized != "" && claims.Authorized != id ||
		len(checked.Audience) > 1 && claims.Authorized != id {
		return identity{}, failure
	}
	who := identity{Issuer: checked.Issuer, Subject: checked.Subject}
	if previous != nil && (who.Issuer != previous.Issuer || who.Subject != previous.Subject) {
		return identity{}, errors.New("ChatGPT returned a different account. Add another provider for it")
	}
	if claims.Verified {
		who.Email = claims.Email
	}
	return who, nil
}

func tokenExchange(ctx context.Context, form url.Values, previous *tokens) (tokens, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return tokens{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client().Do(req)
	if err != nil {
		return tokens{}, errors.New("ChatGPT authentication is unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return tokens{}, errors.New("ChatGPT rejected the session exchange. Sign in again")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
	defer clear(data)
	var reply struct {
		Access   string          `json:"access_token"`
		Refresh  string          `json:"refresh_token"`
		Identity string          `json:"id_token"`
		Type     string          `json:"token_type"`
		Scope    string          `json:"scope"`
		Expires  int64           `json:"expires_in"`
		Earliest json.RawMessage `json:"earliest_refresh_at"`
	}
	if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &reply) != nil ||
		reply.Access == "" || !strings.EqualFold(reply.Type, "Bearer") || reply.Expires <= 0 || reply.Expires > 365*86400 {
		return tokens{}, errors.New("Invalid ChatGPT session response")
	}
	value := tokens{Access: reply.Access, Refresh: reply.Refresh, IDToken: reply.Identity, Scopes: strings.Fields(reply.Scope), Expiry: time.Now().Unix() + reply.Expires}
	if previous != nil {
		if previous.Refresh != "" && value.Refresh == "" {
			return tokens{}, errors.New("ChatGPT did not return a replacement refresh token")
		}
		if reply.Scope == "" {
			value.Scopes = previous.Scopes
		}
		if value.IDToken == "" {
			value.IDToken = previous.IDToken
		}
	}
	var earliest int64
	if json.Unmarshal(reply.Earliest, &earliest) != nil {
		var text string
		if json.Unmarshal(reply.Earliest, &text) == nil {
			if at, err := time.Parse(time.RFC3339, text); err == nil {
				earliest = at.Unix()
			}
		}
	}
	if earliest > 0 {
		value.Earliest = &earliest
	}
	return value, nil
}
