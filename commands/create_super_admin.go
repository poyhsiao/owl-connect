package commands

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"go.laravel.com/console"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"app/models"
)

// CreateSuperAdmin creates the first platform administrator of a fresh
// install. Registration only creates pending accounts, and approving them is
// a SuperAdmin power (ADR-0007), so a new deployment has no way in without
// this command. It refuses to add a second SuperAdmin unless --force is set.
type CreateSuperAdmin struct {
	name     string
	email    string
	password string
	force    bool
}

func (*CreateSuperAdmin) Name() string { return "user:create-super-admin" }

func (*CreateSuperAdmin) Description() string {
	return "Create the first platform SuperAdmin"
}

func (c *CreateSuperAdmin) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.name, "name", "", "the SuperAdmin's name")
	flags.StringVar(&c.email, "email", "", "the SuperAdmin's email address")
	flags.StringVar(&c.password, "password", "", "the SuperAdmin's password (prompted when empty)")
	flags.BoolVar(&c.force, "force", false, "create the account even if a SuperAdmin already exists")
}

func (c *CreateSuperAdmin) Run(ctx context.Context, out *console.Console) error {
	existing, err := model.Query[models.User]().WhereEq("is_super_admin", true).Exists(ctx)
	if err != nil {
		return err
	}
	if existing && !c.force {
		out.Warn("A SuperAdmin already exists; pass --force to create another one.")
		return nil
	}

	name, err := askWhenEmpty(ctx, out, c.name, "What is the SuperAdmin's name?")
	if err != nil {
		return err
	}
	email, err := askWhenEmpty(ctx, out, c.email, "What is their email address?")
	if err != nil {
		return err
	}

	form := &superAdminForm{Name: name, Email: strings.ToLower(email)}
	_, err = validation.Validate(ctx, form,
		rule.Field(&form.Name, rule.Required, rule.Max(255)),
		rule.Field(&form.Email, rule.Required, rule.Email, model.Unique[models.User]()),
	)
	if err != nil {
		return err
	}

	password := c.password
	if password == "" {
		password, err = out.Secret(ctx, "Choose a password", console.Required(), console.Validate(func(answer string) error {
			if len(answer) < 8 {
				return errors.New("The password must be at least 8 characters.")
			}
			return nil
		}))
		if err != nil {
			return err
		}
	} else if len(password) < 8 {
		return errors.New("--password must be at least 8 characters")
	}

	hashed, err := hash.Make(ctx, password)
	if err != nil {
		return err
	}

	user := models.User{
		Name:         form.Name,
		Email:        form.Email,
		Password:     hashed,
		Status:       models.UserStatusActive,
		IsSuperAdmin: true,
	}
	if err := model.Create(ctx, &user); err != nil {
		return err
	}

	out.Success(fmt.Sprintf("Created SuperAdmin %s <%s>. Sign in and approve pending registrations on /admin/approvals.", user.Name, user.Email))
	return nil
}

// superAdminForm carries the prompted values through the same validation
// rules the registration form uses.
type superAdminForm struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// askWhenEmpty prompts for value when the flag did not provide it, so the
// command works both interactively and in scripts.
func askWhenEmpty(ctx context.Context, out *console.Console, value, question string) (string, error) {
	if value != "" {
		return strings.TrimSpace(value), nil
	}
	return out.Ask(ctx, question, console.Required())
}
