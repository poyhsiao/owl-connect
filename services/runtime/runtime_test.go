package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"
)

func TestValidateInputDepthRejectsDeepInput(t *testing.T) {
	deep := map[string]any{"leaf": true}
	for range 101 {
		deep = map[string]any{"nested": deep}
	}
	if err := validateInputDepth(deep, 0); err == nil {
		t.Fatal("validateInputDepth accepted input nested 101 levels deep")
	}
}

func TestRequestHashKeepsLegacyEncodingWithoutConnectionID(t *testing.T) {
	in := ExecuteActionInput{ActionID: "example.echo", ConnectionName: "default", Input: map[string]any{"a": 1}}
	legacy := sha256.New()
	legacy.Write([]byte(fmt.Sprintf("%s|%s|%d|", in.ActionID, in.ConnectionName, int64(7))))
	encoded, err := json.Marshal(in.Input)
	if err != nil {
		t.Fatalf("marshal input: %v", err)
	}
	legacy.Write(encoded)
	if got, want := requestHash(in, 7), hex.EncodeToString(legacy.Sum(nil)); got != want {
		t.Fatalf("requestHash = %s, want legacy hash %s", got, want)
	}

	withID := in
	withID.ConnectionID = "123"
	if requestHash(withID, 7) == requestHash(in, 7) {
		t.Fatal("connection id must change the request fingerprint")
	}
}
