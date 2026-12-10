package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/insomeniacism/komunikasi/internal/application/repositories"
	"github.com/insomeniacism/komunikasi/internal/application/services"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

// instanceKeys loads the instance actor key pair, creating it on first start.
func instanceKeys(ctx context.Context, repo repositories.AdminRepository, gen services.KeyGenerator) (string, string, error) {
	pub, errPub := repo.GetSetting(ctx, "instance_public_key")
	priv, errPriv := repo.GetSetting(ctx, "instance_private_key")
	if errPub == nil && errPriv == nil && pub != "" && priv != "" {
		return pub, priv, nil
	}
	if (errPub != nil && !errors.Is(errPub, domerrors.ErrNotFound)) || (errPriv != nil && !errors.Is(errPriv, domerrors.ErrNotFound)) {
		return "", "", errors.Join(errPub, errPriv)
	}
	pub, priv, err := gen.GenerateRSAKeyPair()
	if err != nil {
		return "", "", err
	}
	if err := repo.SetSetting(ctx, "instance_private_key", priv); err != nil {
		return "", "", err
	}
	if err := repo.SetSetting(ctx, "instance_public_key", pub); err != nil {
		return "", "", err
	}
	return pub, priv, nil
}

// adminCommand implements `komunikasi-server admin ...` and returns the exit code.
func adminCommand(ctx context.Context, args []string, users repositories.UserRepository, admin repositories.AdminRepository) int {
	usage := func() int {
		fmt.Fprintln(os.Stderr, "usage: komunikasi-server admin role <username> <user|moderator|admin>")
		fmt.Fprintln(os.Stderr, "       komunikasi-server admin unsuspend <username>")
		return 2
	}
	if len(args) < 2 {
		return usage()
	}
	u, err := users.FindByUsername(ctx, args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "user %q: %v\n", args[1], err)
		return 1
	}
	switch args[0] {
	case "role":
		if len(args) != 3 {
			return usage()
		}
		switch args[2] {
		case models.RoleUser, models.RoleModerator, models.RoleAdmin:
		default:
			return usage()
		}
		if err := admin.SetRole(ctx, u.ID, args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("%s is now %s\n", u.Username, args[2])
	case "unsuspend":
		if err := admin.SetSuspended(ctx, u.ID, nil); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("%s reinstated\n", u.Username)
	default:
		return usage()
	}
	return 0
}
