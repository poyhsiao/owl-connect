// Command owl is the Go CLI for the /v1 runtime API.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"app/sdk/owl"
)

func main() {
	err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "owl:", err)
		os.Exit(1)
	}
}

// run executes one CLI invocation. It is separate from main so tests can
// drive it against an httptest server.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("owl", flag.ContinueOnError)
	flags.SetOutput(stderr)
	baseURL := flags.String("url", os.Getenv("OWL_BASE_URL"), "runtime API base URL")
	token := flags.String("token", os.Getenv("OWL_RUNTIME_TOKEN"), "Workspace Runtime Token")
	if err := flags.Parse(args); err != nil {
		return err
	}
	rest := flags.Args()
	if len(rest) == 0 {
		return errors.New("usage: owl [-url URL] [-token TOKEN] <providers|actions|execute> ...")
	}
	if *baseURL == "" {
		return errors.New("set -url or OWL_BASE_URL")
	}
	client := owl.New(*baseURL, *token)

	switch rest[0] {
	case "providers":
		if len(rest) != 1 {
			return errors.New("usage: owl providers")
		}
		providers, err := client.Providers(ctx)
		if err != nil {
			return err
		}
		for _, provider := range providers {
			fmt.Fprintf(stdout, "%s\t%s\n", provider.Service, provider.DisplayName)
		}
	case "actions":
		if len(rest) != 1 {
			return errors.New("usage: owl actions")
		}
		actions, err := client.Actions(ctx)
		if err != nil {
			return err
		}
		for _, action := range actions {
			fmt.Fprintf(stdout, "%s\t%s\n", action.ID, action.Name)
		}
	case "execute":
		return runExecute(ctx, client, rest[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown command %q", rest[0])
	}

	return nil
}

func runExecute(ctx context.Context, client *owl.Client, args []string, stdout, stderr io.Writer) error {
	actionID := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		actionID = args[0]
		args = args[1:]
	}
	flags := flag.NewFlagSet("owl execute", flag.ContinueOnError)
	flags.SetOutput(stderr)
	connection := flags.String("connection", "", "Connection name (default: the provider default)")
	input := flags.String("input", "", "JSON object passed to the action")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if actionID == "" {
		if flags.NArg() != 1 {
			return errors.New("usage: owl execute <actionId> [-connection name] [-input JSON]")
		}
		actionID = flags.Arg(0)
	}
	var payload map[string]any
	if *input != "" {
		if err := json.Unmarshal([]byte(*input), &payload); err != nil {
			return fmt.Errorf("invalid -input: %w", err)
		}
	}
	execution, err := client.Execute(ctx, actionID, *connection, payload)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, string(execution.Body))

	return err
}
