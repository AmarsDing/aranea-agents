package service

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"aranea-agents/internal/biz/automation"
)

func (s *ControlPlaneService) authorizeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	principal, err := requireControlPlanePermission(r.Context(), "coding.manage")
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	query := r.URL.Query()
	if query.Get("response_type") != "code" {
		writeOAuthError(w, http.StatusBadRequest, "unsupported_response_type", "only response_type=code is supported")
		return
	}
	client, ok := s.oauthClient(query.Get("client_id"))
	if !ok {
		writeOAuthError(w, http.StatusBadRequest, "invalid_client", "unknown client_id")
		return
	}
	redirectURI := query.Get("redirect_uri")
	if !validRedirectURI(client, redirectURI) {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "redirect_uri is not registered for this client")
		return
	}
	if query.Get("code_challenge_method") != "S256" || !validPKCEChallenge(query.Get("code_challenge")) {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "a valid S256 code_challenge is required")
		return
	}
	deviceID := strings.TrimSpace(query.Get("device_id"))
	pairingCode := strings.TrimSpace(query.Get("pairing_code"))
	if deviceID == "" || pairingCode == "" || s.devices == nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "device_id and pairing_code are required")
		return
	}
	device, err := s.devices.GetDevice(r.Context(), deviceID)
	if err != nil || device.Status != automation.StatusPairing || device.WorkspaceID != principal.EffectiveWorkspaceID() || device.TokenVersion != principal.TokenVersion {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "device is not pairable by this principal")
		return
	}
	consumedDeviceID, err := s.devices.ConsumePairingCode(r.Context(), hashAutomationSecret(pairingCode))
	if err != nil || consumedDeviceID != deviceID {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "pairing code is invalid, expired or already used")
		return
	}
	code, err := newAutomationSecret()
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	if err := s.devices.CreateAuthorizationCode(r.Context(), automation.AuthorizationCode{CodeHash: hashAutomationSecret(code),
		DeviceID: deviceID, ClientID: client.ClientID, RedirectURI: redirectURI, Challenge: query.Get("code_challenge"),
		Scopes: device.Scopes, ExpiresAt: time.Now().UTC().Add(controlPlaneCodeTTL)}); err != nil {
		writeControlPlaneError(w, err)
		return
	}
	redirect, _ := url.Parse(redirectURI)
	params := redirect.Query()
	params.Set("code", code)
	if state := query.Get("state"); state != "" {
		params.Set("state", state)
	}
	redirect.RawQuery = params.Encode()
	http.Redirect(w, r, redirect.String(), http.StatusFound)
}

func (s *ControlPlaneService) tokenHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "invalid form body")
		return
	}
	if r.PostForm.Get("grant_type") != "authorization_code" {
		writeOAuthError(w, http.StatusBadRequest, "unsupported_grant_type", "only authorization_code is supported")
		return
	}
	client, ok := s.oauthClient(r.PostForm.Get("client_id"))
	if !ok {
		writeOAuthError(w, http.StatusUnauthorized, "invalid_client", "unknown client_id")
		return
	}
	code := r.PostForm.Get("code")
	verifier := r.PostForm.Get("code_verifier")
	redirectURI := r.PostForm.Get("redirect_uri")
	if code == "" || !validPKCEVerifier(verifier) || !validRedirectURI(client, redirectURI) || s.devices == nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_request", "code, code_verifier and a registered redirect_uri are required")
		return
	}
	stored, err := s.devices.ConsumeAuthorizationCode(r.Context(), hashAutomationSecret(code))
	if err != nil {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "authorization code is invalid, expired or already used")
		return
	}
	if stored.ClientID != client.ClientID || stored.RedirectURI != redirectURI || !pkceMatches(verifier, stored.Challenge) {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "authorization code does not match this client or verifier")
		return
	}
	token, err := newAutomationSecret()
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	activated, err := s.devices.ActivateDevice(r.Context(), stored.DeviceID, hashAutomationSecret(token), time.Now().UTC().Add(controlPlaneTokenTTL))
	if err != nil {
		writeControlPlaneError(w, err)
		return
	}
	if !activated {
		writeOAuthError(w, http.StatusBadRequest, "invalid_grant", "device is no longer pairable")
		return
	}
	writeControlPlaneJSON(w, http.StatusOK, map[string]any{"access_token": token, "token_type": "Bearer",
		"expires_in": int(controlPlaneTokenTTL.Seconds()), "scope": normalizeScopeList(stored.Scopes)})
}

func pkceMatches(verifier, challenge string) bool {
	if !validPKCEVerifier(verifier) || !validPKCEChallenge(challenge) {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	expected := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(expected), []byte(challenge)) == 1
}

func validPKCEChallenge(challenge string) bool {
	decoded, err := base64.RawURLEncoding.DecodeString(challenge)
	return err == nil && len(challenge) == 43 && len(decoded) == sha256.Size
}

func validPKCEVerifier(verifier string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	for _, char := range verifier {
		if (char >= 'A' && char <= 'Z') || (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') ||
			char == '-' || char == '.' || char == '_' || char == '~' {
			continue
		}
		return false
	}
	return true
}

func writeOAuthError(w http.ResponseWriter, status int, code, description string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": description})
}
