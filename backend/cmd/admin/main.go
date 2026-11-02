// Command admin is the break-glass tool for the Platform Admin account, run from a shell on the server (it connects to the database
// itself; it is not an API). Use it only when nobody can sign in as Platform Admin.
//
//	echo 'a-new-long-password' | go run ./cmd/admin create-platform-admin -email you@example.ph
//	read -rs P; echo "$P" | go run ./cmd/admin reset-password -email you@example.ph [-reset-mfa]
//
// The password is read from standard input (not a flag, so it stays out of shell history and process lists). The account must choose
// its own password at the next sign-in, all its sessions end, and every use is written to the audit trail.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/config"
	"github.com/agriconnect/backend/internal/database"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/service"
	"github.com/joho/godotenv"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd, args := os.Args[1], os.Args[2:]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	email := fs.String("email", "", "the Platform Admin's e-mail address")
	first := fs.String("first", "", "first name (create only)")
	last := fs.String("last", "", "last name (create only)")
	resetMFA := fs.Bool("reset-mfa", false, "also remove two-step sign-in (the person lost their phone)")
	_ = fs.Parse(args)
	if *email == "" || (cmd != "create-platform-admin" && cmd != "reset-password") {
		usage()
	}

	password, err := bufio.NewReader(os.Stdin).ReadString('\n')
	password = strings.TrimRight(password, "\r\n")
	if password == "" && err != nil {
		fail("read the new password from standard input (one line)")
	}

	_ = godotenv.Load()
	cfg := config.Load()
	client, err := database.Connect(cfg.MongoURI)
	if err != nil {
		fail("connect to the database: " + err.Error())
	}
	defer client.Disconnect(context.Background())
	db := client.Database(cfg.DBName)
	users := repository.NewUserRepository(database.GetCollection(client, cfg.DBName, "users"))
	audit := service.NewAuditService(repository.NewAuditRepository(db, cfg.AuditRetentionDays), users)
	bg := service.NewBreakGlass(users, repository.NewSessionRepository(db), audit)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	switch cmd {
	case "create-platform-admin":
		err = bg.CreatePlatformAdmin(ctx, *email, password, *first, *last)
	case "reset-password":
		err = bg.ResetPlatformAdmin(ctx, *email, password, *resetMFA)
	}
	if err != nil {
		fail(err.Error())
	}
	fmt.Println("done: the account must choose its own password at its next sign-in, and every session of it has ended")
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: admin create-platform-admin|reset-password -email <address> [-first N -last N] [-reset-mfa]   (new password on standard input)")
	os.Exit(2)
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "admin:", msg)
	os.Exit(1)
}
