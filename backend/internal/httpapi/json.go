package httpapi

import (
	"encoding/json"
	"net/http"
)

// Error codes shared by all handlers. Add new ones here so the frontend's
// ApiError codes (frontend/src/lib/api/types.ts) stay in sync.
const (
	CodeBadRequest       = "bad_request"
	CodeUnauthorized     = "unauthorized"
	CodeForbidden        = "forbidden"
	CodeNotFound         = "not_found"
	CodeMethodNotAllowed = "method_not_allowed"
	CodeConflict         = "conflict"
	CodeTooManyRequests  = "too_many_requests"
	CodeInternal         = "internal"

	CodeInvalidCredentials = "invalid_credentials" //nolint:gosec // error code, not a credential
	CodeAccountDisabled    = "account_disabled"    // login: correct password, disabled account
	CodeMethodDisabled     = "method_disabled"     // 403: sign-in method not in BEDOCU_AUTH_METHODS
	CodeSignupDisabled     = "signup_disabled"     // 403: BEDOCU_AUTH_SIGNUP is off
	CodeInvalidCode        = "invalid_code"        // 401/400: email code or magic link wrong, expired or used
	CodeMailUnavailable    = "mail_unavailable"    // 503: no SMTP and no dev mode
	CodeEmailMissing       = "email_missing"       // 400: the account has no email
	CodeEmailVerified      = "email_verified"      // 409: the email is already verified
	CodeLastSignInMethod   = "last_sign_in_method" // 409: unlinking the account's only way in
	CodeInvalidPasskey     = "invalid_passkey"     // 400/401: passkey ceremony expired or the credential failed verification
	CodePasskeyTaken       = "passkey_taken"       // 409: the credential is registered already
	CodeInvalidProvider    = "invalid_provider"    // 400: SSO provider field invalid (message names it)
	CodeProviderNameTaken  = "provider_name_taken" // 409: another SSO provider has this name
	CodeSecretKeyMissing   = "secret_key_missing"  // 409: storing an SSO, TOTP or webhook secret without BEDOCU_SECRET_KEY
	CodeTOTPEnabled        = "totp_enabled"        // 409: TOTP setup while TOTP is on
	CodeTOTPNotSetUp       = "totp_not_set_up"     // 409: TOTP enable/disable without a setup
	CodeMFAExpired         = "mfa_expired"         // 401: no or expired TOTP sign-in challenge: start over
	// 409: PATCH/DELETE of an SSO provider declared in BEDOCU_SSO_PROVIDERS.
	CodeProviderManagedByEnv = "provider_managed_by_env"

	// API keys (v9.0.0).
	CodeInvalidToken      = "invalid_token"      // 401: API key unknown, expired or revoked
	CodeInsufficientScope = "insufficient_scope" // 403: the API key lacks the route's scope
	CodeSessionRequired   = "session_required"   // 403: the route never works with an API key
	CodeInvalidScope      = "invalid_scope"      // 400: API key create with an unknown scope
	CodeAPIKeyLimit       = "api_key_limit"      //nolint:gosec // error code, not a credential (409: the user has the maximum number of API keys)

	// OAuth provider (v9.0.0). The token endpoint answers RFC 6749 errors instead.
	CodeInvalidOAuthRequest = "invalid_oauth_request" // 400: authorization request with a bad client_id or redirect_uri; never redirected
	CodeConsentRequired     = "consent_required"      // 409: the remembered consent no longer covers the request

	// Webhooks (v9.0.0).
	CodeWebhookLimit    = "webhook_limit"    // 409: the maximum number of webhooks exists
	CodeWebhookDisabled = "webhook_disabled" // 409: redelivery of a webhook that is switched off

	CodeDiscoveryFailed = "discovery_failed" // 502: OpenID discovery of an SSO issuer failed

	CodePreconditionRequired = "precondition_required" // 428: document save without If-Match
	CodeProjectNameTaken     = "project_name_taken"    // 409: owner already has a project with this name
	CodeProjectNotEmpty      = "project_not_empty"     // 409: delete of a project with documents
	CodeFolderTaken          = "folder_taken"          // 409: folder rename onto an existing folder
	CodeCollectionNameTaken  = "collection_name_taken" // 409: the project already has a collection with this name
	CodeCollectionNotEmpty   = "collection_not_empty"  // 409: delete of a collection with documents
	CodeInvalidLocation      = "invalid_location"      // 400: collection of another project, or a folder without a collection
	CodeInvalidType          = "invalid_type"          // 400: document type not documentation, install, diagram or todo
	CodeVersionConflict      = "version_conflict"      // 409: stale If-Match; body also has "current"

	CodeTooLarge        = "too_large"        // 413: upload over uploads.max_upload_mb
	CodeUnsupportedType = "unsupported_type" // 415: upload type not in uploads.allowed_types

	CodeUsernameTaken = "username_taken"  // 409: admin create user
	CodeEmailTaken    = "email_taken"     // 409: another account has this email
	CodeRoleNameTaken = "role_name_taken" // 409: role create/rename
	CodeBuiltinRole   = "builtin_role"    // 400: rename/delete/bind a built-in role
	CodeLastAdmin     = "last_admin"      // 409: would leave no active admin

	CodeWrongPassword = "wrong_password" // 400: current password check failed (password change, account delete)

	CodeShareExists = "share_exists" // 409: the document already has a live public link

	CodeViewOnly = "view_only" // 403: document content in a view-only project; body also has "document"

	CodeDocumentLocked = "document_locked" // 423: another editor holds the edit lock; body also has "lock"

	CodeTemplateNameTaken = "template_name_taken" // 409: the workspace or project already has a template with this name
	CodeInvalidName       = "invalid_name"        // 400: custom emoji name not [a-z0-9_+-]{1,32}
	CodeEmojiNameTaken    = "emoji_name_taken"    // 409: a custom emoji with this name exists

	CodeInvalidIcon  = "invalid_icon"   // 400: project/collection icon not [a-z0-9-]{0,48}
	CodeInvalidColor = "invalid_color"  // 400: project/collection color not in the palette
	CodeRoleNotBound = "role_not_bound" // 400: collection override for a role without a project binding

	CodeSubjectNotBound = "subject_not_bound" // 400: collection entry for a user or group without a project entry
	CodeGroupNameTaken  = "group_name_taken"  // 409: a group with this name exists (case-insensitive)

	CodeSignupBlocked  = "signup_blocked"  // 403: a sign-up blacklist rule matched (also a /login/done error)
	CodeContentBlocked = "content_blocked" // 422: a content blacklist rule (reject) matched; the message names the text

	// 403: an admin asked the user for a new password; only GET /me and
	// PUT /me/password work until then (v6.0.0; written by requirePasswordChanged).
	CodePasswordChangeRequired = "password_change_required"
	CodeInvalidPattern         = "invalid_pattern" // 400: blacklist rule pattern doesn't parse (regex, IP/CIDR, email)
)

// ErrorBody is the JSON error envelope: {"error":{"code":"...","message":"..."}}.
type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail is the payload of ErrorBody.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WriteJSON writes v as a JSON response with the given status code.
// Encoding errors are not reported: headers are already sent at that point.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes the standard JSON error envelope.
func WriteError(w http.ResponseWriter, status int, code, msg string) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	WriteJSON(w, status, ErrorBody{Error: ErrorDetail{Code: code, Message: msg}})
}
