package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"allocwatch/server/internal/store"
)

// A token is awt_<id>_<secret>. The id finds the row, so the secret itself is
// never part of a database lookup. The secret is 256 random bits, which makes a
// plain SHA-256 enough: there is nothing to guess with a dictionary.
var tokenForm = regexp.MustCompile(`^awt_([0-9a-f]{16})_([0-9a-f]{64})$`)

// NewToken returns a token to show once and the credential to store.
func NewToken() (string, store.Credential) {
	var id [8]byte
	var secret [32]byte
	// crypto/rand.Read never returns an error. It ends the program instead.
	_, _ = rand.Read(id[:])
	_, _ = rand.Read(secret[:])
	idText, secretText := hex.EncodeToString(id[:]), hex.EncodeToString(secret[:])
	return "awt_" + idText + "_" + secretText, store.Credential{ID: idText, Hash: hashSecret(secretText)}
}

var errTokenForm = errors.New("a token looks like awt_<16 hex>_<64 hex>")

// ParseToken returns the credential to store for a token made by NewToken.
func ParseToken(token string) (store.Credential, error) {
	parts := tokenForm.FindStringSubmatch(token)
	if parts == nil {
		return store.Credential{}, errTokenForm
	}
	return store.Credential{ID: parts[1], Hash: hashSecret(parts[2])}, nil
}

func hashSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

var errUnauthorized = errors.New("missing or unknown token")

// authenticate finds the repository the bearer token belongs to. Every kind of
// bad token gets the same error, so a caller cannot tell which part was wrong.
func (s *Server) authenticate(r *http.Request) (repoID int64, repo string, err error) {
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 {
		return 0, "", errUnauthorized
	}
	scheme, token, _ := strings.Cut(headers[0], " ")
	parts := tokenForm.FindStringSubmatch(token)
	if !strings.EqualFold(scheme, "Bearer") || parts == nil {
		return 0, "", errUnauthorized
	}
	repoID, repo, want, err := s.store.CredentialByID(r.Context(), parts[1])
	known := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return 0, "", err
	}
	if !known {
		want = make([]byte, sha256.Size)
	}
	if subtle.ConstantTimeCompare(hashSecret(parts[2]), want) != 1 || !known {
		return 0, "", errUnauthorized
	}
	return repoID, repo, nil
}
