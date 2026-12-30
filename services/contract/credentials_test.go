package contract

import (
	"errors"
	"testing"

	"app/models"
)

func TestConnectionStatusError(t *testing.T) {
	cases := []struct {
		name string
		conn models.Connection
		want *RuntimeError
	}{
		{
			name: "oauth reauth required",
			conn: models.Connection{Name: "default", Provider: "zoom", Status: models.ConnectionReauthRequired, AuthType: models.AuthOAuth2},
			want: ErrOAuthReauthRequired,
		},
		{
			name: "non oauth reauth status is inactive",
			conn: models.Connection{Name: "default", Provider: "github", Status: models.ConnectionReauthRequired, AuthType: models.AuthAPIKey},
			want: ErrConnectionInactive,
		},
		{
			name: "retired connection",
			conn: models.Connection{Name: "old", Provider: "github", Status: models.ConnectionRetired, AuthType: models.AuthOAuth2},
			want: ErrConnectionInactive,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ConnectionStatusError(&tc.conn)
			var runtimeErr *RuntimeError
			if !errors.As(err, &runtimeErr) || runtimeErr.Code != tc.want.Code || runtimeErr.Status != tc.want.Status {
				t.Fatalf("ConnectionStatusError() = %v, want %s/%d", err, tc.want.Code, tc.want.Status)
			}
		})
	}
}
