// Package passkeys implements passkey (WebAuthn) sign-in (decided
// 2026-12-14, v5.0.0): discoverable credentials only, registered from
// Settings → Security and used on the login page. Credentials live in the
// passkeys table; ceremony state lives in memory for CeremonyTTL (one
// process, like edit locks).
package passkeys

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/vukilis/bedocu/internal/db"
	"github.com/vukilis/bedocu/internal/db/gen"
)

// DefaultName is the name of a passkey registered without one.
const DefaultName = "Passkey"

// MaxNameLen is the longest passkey name, in runes.
const MaxNameLen = 64

var (
	// ErrNotFound: no such passkey of the user.
	ErrNotFound = errors.New("passkey not found")
	// ErrCeremony: the ceremony is unknown, expired, of another kind or of
	// another user.
	ErrCeremony = errors.New("passkey ceremony expired or unknown")
	// ErrInvalid: the credential failed parsing or verification.
	ErrInvalid = errors.New("passkey verification failed")
	// ErrTaken: the credential is registered already.
	ErrTaken = errors.New("passkey already registered")
	// ErrBusy: too many ceremonies are open at once.
	ErrBusy = errors.New("too many passkey ceremonies")
	// ErrLastSignInMethod: deleting would leave the account no way in.
	ErrLastSignInMethod = errors.New("last sign-in method")
)

// Config holds the dependencies of a Service.
type Config struct {
	DB *db.DB
	// BaseURL is BEDOCU_BASE_URL: its host is the RP ID, the URL itself
	// the only accepted origin.
	BaseURL string
	// RPName is BEDOCU_WEBAUTHN_RP_NAME.
	RPName string
	// Now defaults to time.Now.
	Now func() time.Time
}

// Service registers passkeys and verifies passkey sign-ins.
type Service struct {
	db         *db.DB
	wa         *webauthn.WebAuthn
	ceremonies *ceremonies
	now        func() time.Time
}

// New builds the service from the base URL and the RP name.
func New(cfg Config) (*Service, error) {
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Hostname() == "" {
		return nil, fmt.Errorf("passkeys: invalid base URL %q", cfg.BaseURL)
	}
	name := cfg.RPName
	if name == "" {
		name = "bedocu"
	}
	origin := u.Scheme + "://" + u.Host
	wa, err := webauthn.New(&webauthn.Config{
		RPID:                  u.Hostname(),
		RPDisplayName:         name,
		RPOrigins:             []string{origin},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: protocol.ResidentKeyRequired(),
			UserVerification:   protocol.VerificationPreferred,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("passkeys: %w", err)
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Service{db: cfg.DB, wa: wa, ceremonies: newCeremonies(now), now: now}, nil
}

// UserHandle is the WebAuthn user handle of a user: the id as 8 bytes
// big-endian.
func UserHandle(userID int64) []byte {
	return binary.BigEndian.AppendUint64(nil, uint64(userID)) //nolint:gosec // ids are positive
}

// userFromHandle reverses UserHandle.
func userFromHandle(h []byte) (int64, bool) {
	if len(h) != 8 {
		return 0, false
	}
	id := int64(binary.BigEndian.Uint64(h)) //nolint:gosec // checked below
	return id, id > 0
}

// waUser adapts a user and their passkeys to webauthn.User.
type waUser struct {
	u     gen.User
	creds []webauthn.Credential
}

func (w *waUser) WebAuthnID() []byte   { return UserHandle(w.u.ID) }
func (w *waUser) WebAuthnName() string { return w.u.Username }
func (w *waUser) WebAuthnDisplayName() string {
	if w.u.DisplayName != "" {
		return w.u.DisplayName
	}
	return w.u.Username
}
func (w *waUser) WebAuthnCredentials() []webauthn.Credential { return w.creds }

// credential converts a stored passkey to the library's record.
func credential(p gen.Passkey) webauthn.Credential {
	var transports []protocol.AuthenticatorTransport
	for t := range strings.SplitSeq(p.Transports, ",") {
		if t != "" {
			transports = append(transports, protocol.AuthenticatorTransport(t))
		}
	}
	return webauthn.Credential{
		ID:              p.CredentialID,
		PublicKey:       p.PublicKey,
		AttestationType: p.AttestationType,
		Transport:       transports,
		Flags: webauthn.CredentialFlags{
			UserPresent:    true,
			BackupEligible: p.BackupEligible,
			BackupState:    p.BackupState,
		},
		Authenticator: webauthn.Authenticator{AAGUID: p.Aaguid, SignCount: uint32(p.SignCount)}, //nolint:gosec // stored from a uint32
	}
}

// loadUser reads a user with their passkeys.
func (s *Service) loadUser(ctx context.Context, userID int64) (*waUser, []gen.Passkey, error) {
	u, err := s.db.Read.GetUserByID(ctx, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("get user: %w", err)
	}
	list, err := s.db.Read.ListPasskeys(ctx, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("list passkeys: %w", err)
	}
	w := &waUser{u: u, creds: make([]webauthn.Credential, len(list))}
	for i, p := range list {
		w.creds[i] = credential(p)
	}
	return w, list, nil
}

// List returns a user's passkeys, oldest first.
func (s *Service) List(ctx context.Context, userID int64) ([]gen.Passkey, error) {
	list, err := s.db.Read.ListPasskeys(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list passkeys: %w", err)
	}
	return list, nil
}

// Count returns how many passkeys a user has.
func (s *Service) Count(ctx context.Context, userID int64) (int64, error) {
	n, err := s.db.Read.CountUserPasskeys(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("count passkeys: %w", err)
	}
	return n, nil
}

// BeginRegistration starts adding a passkey to a user: the creation
// options (the publicKey member of navigator.credentials.create) and the
// ceremony key for the cookie. The user's passkeys are excluded.
func (s *Service) BeginRegistration(ctx context.Context, userID int64) (*protocol.PublicKeyCredentialCreationOptions, string, error) {
	u, _, err := s.loadUser(ctx, userID)
	if err != nil {
		return nil, "", err
	}
	creation, session, err := s.wa.BeginRegistration(u,
		webauthn.WithExclusions(webauthn.Credentials(u.creds).CredentialDescriptors()),
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
	)
	if err != nil {
		return nil, "", fmt.Errorf("begin registration: %w", err)
	}
	key, err := s.ceremonies.put(ceremony{kind: kindRegister, userID: userID, data: *session})
	if err != nil {
		return nil, "", err
	}
	return &creation.Response, key, nil
}

// FinishRegistration verifies the authenticator's answer (the
// PublicKeyCredential JSON) and stores the passkey. Errors: ErrCeremony,
// ErrInvalid, ErrTaken.
func (s *Service) FinishRegistration(ctx context.Context, userID int64, key, name string, credJSON []byte) (gen.Passkey, error) {
	c, ok := s.ceremonies.take(key, kindRegister)
	if !ok || c.userID != userID {
		return gen.Passkey{}, ErrCeremony
	}
	parsed, err := protocol.ParseCredentialCreationResponseBody(bytes.NewReader(credJSON))
	if err != nil {
		return gen.Passkey{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	u, _, err := s.loadUser(ctx, userID)
	if err != nil {
		return gen.Passkey{}, err
	}
	cred, err := s.wa.CreateCredential(u, c.data, parsed)
	if err != nil {
		return gen.Passkey{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	transports := make([]string, 0, len(cred.Transport))
	for _, t := range cred.Transport {
		transports = append(transports, string(t))
	}
	if name == "" {
		name = DefaultName
	}
	err = s.db.Write.CreatePasskey(ctx, gen.CreatePasskeyParams{
		UserID: userID, Name: name, CredentialID: cred.ID, PublicKey: cred.PublicKey,
		AttestationType: cred.AttestationType, Aaguid: nonNil(cred.Authenticator.AAGUID),
		SignCount: int64(cred.Authenticator.SignCount), Transports: strings.Join(transports, ","),
		BackupEligible: cred.Flags.BackupEligible, BackupState: cred.Flags.BackupState,
		Now: s.now().UnixMilli(),
	})
	if db.IsUniqueViolation(err) {
		return gen.Passkey{}, ErrTaken
	}
	if err != nil {
		return gen.Passkey{}, fmt.Errorf("create passkey: %w", err)
	}
	p, err := s.db.Write.GetPasskeyByCredentialID(ctx, cred.ID)
	if err != nil {
		return gen.Passkey{}, fmt.Errorf("read passkey: %w", err)
	}
	return p, nil
}

func nonNil(b []byte) []byte {
	if b == nil {
		return []byte{}
	}
	return b
}

// BeginLogin starts a discoverable sign-in: the request options (the
// publicKey member of navigator.credentials.get) and the ceremony key.
func (s *Service) BeginLogin() (*protocol.PublicKeyCredentialRequestOptions, string, error) {
	assertion, session, err := s.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		return nil, "", fmt.Errorf("begin login: %w", err)
	}
	key, err := s.ceremonies.put(ceremony{kind: kindLogin, data: *session})
	if err != nil {
		return nil, "", err
	}
	return &assertion.Response, key, nil
}

// FinishLogin verifies a sign-in assertion and returns the user id and the
// passkey used (its counter, backup state and last use updated). The caller
// still checks the account (disabled) when it starts the session. Errors:
// ErrCeremony, ErrInvalid (uid set when the account is known).
func (s *Service) FinishLogin(ctx context.Context, key string, credJSON []byte) (int64, gen.Passkey, error) {
	c, ok := s.ceremonies.take(key, kindLogin)
	if !ok {
		return 0, gen.Passkey{}, ErrCeremony
	}
	parsed, err := protocol.ParseCredentialRequestResponseBody(bytes.NewReader(credJSON))
	if err != nil {
		return 0, gen.Passkey{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	var (
		uid    int64
		stored []gen.Passkey
	)
	handler := func(rawID, userHandle []byte) (webauthn.User, error) {
		id, ok := userFromHandle(userHandle)
		if !ok {
			return nil, errors.New("malformed user handle")
		}
		u, list, err := s.loadUser(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errors.New("unknown user")
		}
		if err != nil {
			return nil, err
		}
		uid, stored = id, list
		return u, nil
	}
	_, cred, err := s.wa.ValidatePasskeyLogin(handler, c.data, parsed)
	if err != nil {
		return uid, gen.Passkey{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if cred.Authenticator.CloneWarning {
		return uid, gen.Passkey{}, fmt.Errorf("%w: signature counter went backwards", ErrInvalid)
	}
	var used gen.Passkey
	for _, p := range stored {
		if bytes.Equal(p.CredentialID, cred.ID) {
			used = p
			break
		}
	}
	if used.ID == 0 {
		return uid, gen.Passkey{}, fmt.Errorf("%w: credential vanished", ErrInvalid)
	}
	now := s.now().UnixMilli()
	used.SignCount, used.BackupState, used.LastUsedAt = int64(cred.Authenticator.SignCount), cred.Flags.BackupState, &now
	if err := s.db.Write.TouchPasskey(ctx, gen.TouchPasskeyParams{
		SignCount: used.SignCount, BackupState: used.BackupState, Now: &now, ID: used.ID,
	}); err != nil {
		return uid, gen.Passkey{}, fmt.Errorf("touch passkey: %w", err)
	}
	return uid, used, nil
}

// Rename renames a passkey and returns it with its old name.
func (s *Service) Rename(ctx context.Context, userID, id int64, name string) (gen.Passkey, string, error) {
	var (
		p   gen.Passkey
		old string
	)
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		cur, err := q.GetPasskey(ctx, gen.GetPasskeyParams{ID: id, UserID: userID})
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get passkey: %w", err)
		}
		if _, err := q.RenamePasskey(ctx, gen.RenamePasskeyParams{Name: name, ID: id, UserID: userID}); err != nil {
			return fmt.Errorf("rename passkey: %w", err)
		}
		old, p = cur.Name, cur
		p.Name = name
		return nil
	})
	return p, old, err
}

// Delete deletes a passkey when canSignIn (given the account, its linked
// identities and the number of passkeys left) says the account keeps a way
// in. Errors: ErrNotFound, ErrLastSignInMethod.
func (s *Service) Delete(ctx context.Context, userID, id int64, canSignIn func(u gen.User, identities []gen.UserIdentity, passkeysLeft int64) bool) (gen.Passkey, error) {
	var removed gen.Passkey
	err := s.db.WithTx(ctx, func(q gen.Querier) error {
		p, err := q.GetPasskey(ctx, gen.GetPasskeyParams{ID: id, UserID: userID})
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get passkey: %w", err)
		}
		u, err := q.GetUserByID(ctx, userID)
		if err != nil {
			return fmt.Errorf("get user: %w", err)
		}
		ids, err := q.ListUserIdentities(ctx, userID)
		if err != nil {
			return fmt.Errorf("list identities: %w", err)
		}
		n, err := q.CountUserPasskeys(ctx, userID)
		if err != nil {
			return fmt.Errorf("count passkeys: %w", err)
		}
		if !canSignIn(u, ids, n-1) {
			return ErrLastSignInMethod
		}
		if _, err := q.DeletePasskey(ctx, gen.DeletePasskeyParams{ID: id, UserID: userID}); err != nil {
			return fmt.Errorf("delete passkey: %w", err)
		}
		removed = p
		return nil
	})
	return removed, err
}
