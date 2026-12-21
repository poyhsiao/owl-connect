package commands

import (
	"strings"
	"testing"
)

func TestReadyInDocUsesStatusCell(t *testing.T) {
	tests := []struct {
		name    string
		doc     string
		service string
		want    bool
	}{
		{name: "ready row", doc: "| Example | `example` | no_auth | ready | `example.echo` |", service: "example", want: true},
		{name: "metadata only", doc: "| QuickChart | `quickchart` | api_key | metadata only | `quickchart.build_qr_url` |", service: "quickchart", want: false},
		{name: "not ready prose", doc: "`quickchart` is not ready for publication", service: "quickchart", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := readyInDoc(tt.doc, tt.service); got != tt.want {
				t.Fatalf("readyInDoc() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCheckReadinessOrderKeepsTablesSorted(t *testing.T) {
	tests := []struct {
		name    string
		doc     string
		wantErr string
	}{
		{
			name: "sorted tables skip builtins",
			doc: "| Example | `example` | no_auth | ready | `example.echo` |\n" +
				"| Mail | `mail` | custom_credential | ready | `mail.get_email` |\n" +
				"| Abstract | `abstract` | api_key | ready | `abstract.validate_email` |\n" +
				"| AbuseIPDB | `abuseipdb` | api_key | ready | `abuseipdb.check_ip` |\n\n" +
				"| Alt Text | `alt_text_generator_ai` | api_key | metadata only | `alt_text_generator_ai.generate_alt_text` |",
		},
		{
			name:    "row appended out of order",
			doc:     "| AccuWeather | `accuweather` | api_key | ready | `accuweather.get_current_conditions` |\n| Abstract | `abstract` | api_key | ready | `abstract.validate_email` |",
			wantErr: "abstract is listed after accuweather",
		},
		{
			name: "prose is ignored",
			doc:  "`zebra` and `apple` are mentioned outside a table",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkReadinessOrder(tt.doc)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("checkReadinessOrder() = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("checkReadinessOrder() = %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}
