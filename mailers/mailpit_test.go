package mailers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.laravel.com/mail"
)

func TestMailpitSendMapsMessage(t *testing.T) {
	var received mailpitMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/send" {
			t.Errorf("path = %s, want /api/v1/send", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	err := (&Mailpit{Endpoint: server.URL}).Send(context.Background(), &mail.Email{
		From:        mail.Address{Name: "Owl", Email: "owl@example.com"},
		To:          []mail.Address{{Email: "reader@example.com"}},
		Subject:     "Welcome",
		Text:        "Hello",
		HTML:        "<p>Hello</p>",
		Attachments: []mail.Attachment{mail.AttachData([]byte("report"), "report.txt").WithMime("text/plain")},
		Tags:        map[string]string{"workspace": "1"},
	})
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if received.From.Email != "owl@example.com" || received.To[0].Email != "reader@example.com" {
		t.Fatalf("unexpected recipients: %+v", received)
	}
	if len(received.Attachments) != 1 || received.Attachments[0].Filename != "report.txt" {
		t.Fatalf("unexpected attachments: %+v", received.Attachments)
	}
	if len(received.Tags) != 1 || received.Tags[0] != "workspace:1" {
		t.Fatalf("unexpected tags: %+v", received.Tags)
	}
}

func TestMailpitSendReportsServerError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "mailbox full", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	err := (&Mailpit{Endpoint: server.URL}).Send(context.Background(), &mail.Email{
		From: mail.Address{Email: "owl@example.com"},
		To:   []mail.Address{{Email: "reader@example.com"}},
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "503") || !strings.Contains(err.Error(), "mailbox full") {
		t.Fatalf("unexpected error: %v", err)
	}
}
