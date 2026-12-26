package security

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"app/services/contract"
)

const (
	totpDigits = 6
	totpPeriod = 30
	totpAction = "totp.generate_code"
	totpBase32 = `^[A-Z2-7]+=*$`
)

var totpBase32Pattern = regexp.MustCompile(totpBase32)

type totpCredential struct {
	Website  string `json:"website"`
	Username string `json:"username"`
	Secret   string `json:"secret"`
}

type totpExecutor struct {
	now func() time.Time
}

func NewTotpExecutor() *totpExecutor {
	return &totpExecutor{now: time.Now}
}

func (e *totpExecutor) Execute(_ context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != totpAction {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := readTotpCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	key, err := decodeTotpSecret(credential.Secret)
	if err != nil {
		return nil, err
	}
	now := e.now().UTC()
	timestampMs := now.UnixMilli()
	if timestampMs < 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "timestamp must be non-negative.")
	}
	counter := uint64(timestampMs / 1000 / totpPeriod)
	var message [8]byte
	binary.BigEndian.PutUint64(message[:], counter)
	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(message[:])
	digest := mac.Sum(nil)
	offset := digest[len(digest)-1] & 0x0f
	binaryCode := (int(digest[offset]&0x7f) << 24) |
		(int(digest[offset+1]&0xff) << 16) |
		(int(digest[offset+2]&0xff) << 8) |
		int(digest[offset+3]&0xff)
	code := fmt.Sprintf("%0*d", totpDigits, binaryCode%1000000)
	expiresAtMs := (counter + 1) * totpPeriod * 1000
	remaining := (expiresAtMs - uint64(timestampMs)) / 1000
	if remaining < 1 {
		remaining = 1
	}
	expiresAt := time.UnixMilli(int64(expiresAtMs)).UTC().Format("2006-01-02T15:04:05.000Z")

	return map[string]any{
		"code":             code,
		"expiresAt":        expiresAt,
		"remainingSeconds": remaining,
		"website":          credential.Website,
		"username":         credential.Username,
	}, nil
}

func readTotpCredential(raw string) (totpCredential, error) {
	var credential totpCredential
	if strings.TrimSpace(raw) == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The TOTP Authenticator Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &credential); err != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "The TOTP Authenticator Connection credential must be a JSON object.")
	}
	credential.Website = strings.TrimSpace(credential.Website)
	credential.Username = strings.TrimSpace(credential.Username)
	credential.Secret = strings.TrimSpace(credential.Secret)
	if credential.Website == "" || credential.Username == "" || credential.Secret == "" {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "website, username and secret are required.")
	}
	parsed, err := url.Parse(credential.Website)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return credential, contract.Errorf(contract.ErrCredentialInvalid, "website must be a valid HTTP or HTTPS URL without credentials.")
	}
	if _, err := decodeTotpSecret(credential.Secret); err != nil {
		return credential, err
	}

	return credential, nil
}

func decodeTotpSecret(value string) ([]byte, error) {
	normalized := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(value))
	if !totpBase32Pattern.MatchString(normalized) {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "secret must be a valid Base32-encoded TOTP secret.")
	}
	unpadded := strings.TrimRight(normalized, "=")
	if len(unpadded) < 2 || strings.ContainsAny(unpadded, "=") {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "secret must be a valid Base32-encoded TOTP secret.")
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(unpadded)
	if err != nil || len(key) == 0 {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "secret must be a valid Base32-encoded TOTP secret.")
	}

	return key, nil
}

// keep providers imported for shared redaction helpers used by credential errors.
var _ = providers.ProviderRedactError
