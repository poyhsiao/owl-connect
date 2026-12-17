package commands

import "testing"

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
