// Command admin is the break-glass tool for the Platform Admin account, run from a shell on the server (it connects to the database
// itself; it is not an API). Use it only when nobody can sign in as Platform Admin.
//
//	echo 'a-new-long-password' | go run ./cmd/admin create-platform-admin -email you@example.ph
//	read -rs P; echo "$P" | go run ./cmd/admin reset-password -email you@example.ph [-reset-mfa]
//	go run ./cmd/admin revoke-sessions -user you@example.ph | -tenant <id> | -all
//	go run ./cmd/admin reencrypt
//	go run ./cmd/admin verify-audit [-chain <tenant id>|platform]   (exit 1 when an audit chain is broken)
//
// The password is read from standard input (not a flag, so it stays out of shell history and process lists). The account must choose
// its own password at the next sign-in, all its sessions end, and every use is written to the audit trail.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/agriconnect/backend/internal/config"
	"github.com/agriconnect/backend/internal/database"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/secret"
	"github.com/agriconnect/backend/internal/service"
	"github.com/joho/godotenv"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd, args := os.Args[1], os.Args[2:]
	if cmd == "vapid-keys" { // no database needed: a new sender key pair for notifications on devices
		priv, pub, err := webpush.GenerateVAPIDKeys()
		if err != nil {
			log.Fatalf("could not make the key pair: %v", err)
		}
		fmt.Printf("WEBPUSH_VAPID_PUBLIC_KEY=%s\nWEBPUSH_VAPID_PRIVATE_KEY=%s\nWEBPUSH_SUBJECT=mailto:you@your-domain\n", pub, priv)
		return
	}
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	email := fs.String("email", "", "the Platform Admin's e-mail address (create-platform-admin, reset-password), or the person to sign out (revoke-sessions -user)")
	first := fs.String("first", "", "first name (create only)")
	last := fs.String("last", "", "last name (create only)")
	resetMFA := fs.Bool("reset-mfa", false, "also remove two-step sign-in (the person lost their phone)")
	user := fs.String("user", "", "revoke-sessions: sign out one person, by e-mail")
	tenant := fs.String("tenant", "", "revoke-sessions: sign out everyone in one municipality, by tenant id")
	all := fs.Bool("all", false, "revoke-sessions: sign out everybody")
	chain := fs.String("chain", "", "verify-audit: check only this chain (a tenant id, or \"platform\")")
	_ = fs.Parse(args)

	_ = godotenv.Load()
	cfg := config.Load()

	switch cmd {
	case "create-platform-admin", "reset-password":
		if *email == "" {
			usage()
		}
	case "revoke-sessions":
		n := 0
		for _, set := range []bool{*user != "", *tenant != "", *all} {
			if set {
				n++
			}
		}
		if n != 1 {
			fmt.Fprintln(os.Stderr, "revoke-sessions needs exactly one of -user <e-mail>, -tenant <id>, -all")
			os.Exit(2)
		}
	case "reencrypt", "verify-audit":
	default:
		usage()
	}

	password := ""
	if cmd == "create-platform-admin" || cmd == "reset-password" {
		p, err := bufio.NewReader(os.Stdin).ReadString('\n')
		password = strings.TrimRight(p, "\r\n")
		if password == "" && err != nil {
			fail("read the new password from standard input (one line)")
		}
	}

	client, err := database.Connect(cfg.MongoURI)
	if err != nil {
		fail("connect to the database: " + err.Error())
	}
	defer client.Disconnect(context.Background())
	db := client.Database(cfg.DBName)
	users := repository.NewUserRepository(database.GetCollection(client, cfg.DBName, "users"))
	audit := service.NewAuditService(repository.NewAuditRepository(db, cfg.AuditRetentionDays), users)
	bg := service.NewBreakGlass(users, repository.NewSessionRepository(db), audit)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	switch cmd {
	case "create-platform-admin":
		err = bg.CreatePlatformAdmin(ctx, *email, password, *first, *last)
	case "reset-password":
		err = bg.ResetPlatformAdmin(ctx, *email, password, *resetMFA)
	case "revoke-sessions":
		scope, value := "all", ""
		if *user != "" {
			scope, value = "user", *user
		} else if *tenant != "" {
			scope, value = "tenant", *tenant
		}
		var n int
		if n, err = bg.RevokeSessions(ctx, scope, value); err == nil {
			fmt.Printf("done: %d people were signed out everywhere. Access tokens already issued stop working within about 15 seconds.\n", n)
		}
		if err != nil {
			fail(err.Error())
		}
		return
	case "verify-audit":
		reports, unchained, verr := audit.VerifyChains(ctx, *chain)
		if verr != nil {
			fail(verr.Error())
		}
		broken := 0
		for _, r := range reports {
			if len(r.Problems) == 0 {
				fmt.Printf("ok     chain %-26s %6d entries (%d to %d)\n", r.Chain, r.Checked, r.FirstSeq, r.LastSeq)
				continue
			}
			broken++
			fmt.Printf("BROKEN chain %-26s %6d entries (%d to %d)\n", r.Chain, r.Checked, r.FirstSeq, r.LastSeq)
			for _, p := range r.Problems {
				fmt.Println("         -", p)
			}
		}
		if unchained > 0 {
			fmt.Printf("%d older entries were written before the chain existed and cannot be checked\n", unchained)
		}
		if broken > 0 {
			os.Exit(1)
		}
		return
	case "reencrypt":
		ring, rerr := secret.NewRing(cfg.AIKeyEncryptionKey, cfg.AIKeyEncryptionKeyOld)
		if rerr != nil {
			fail("the encryption key: " + rerr.Error())
		}
		progs := service.NewProgramService(repository.NewProgramRepository(db), users, repository.NewNotificationRepository(db), audit)
		progs.SetRing(ring)
		mfa, e1 := service.ResealMFA(ctx, ring, users)
		ai, e2 := service.ResealAIKeys(ctx, ring, repository.NewAIRepository(db))
		lists, e3 := progs.ResealLists(ctx)
		fmt.Printf("re-encrypted with the current key: %d two-step secrets, %d AI keys, %d beneficiary lists\n", mfa, ai, lists)
		for _, e := range []error{e1, e2, e3} {
			if e != nil {
				fail(e.Error())
			}
		}
		fmt.Println("When every count is 0 on a second run, the previous key (AI_KEY_ENCRYPTION_KEY_PREVIOUS) can be removed.")
		return
	}
	if err != nil {
		fail(err.Error())
	}
	fmt.Println("done: the account must choose its own password at its next sign-in, and every session of it has ended")
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage:\n  admin create-platform-admin|reset-password -email <address> [-first N -last N] [-reset-mfa]   (new password on standard input)\n  admin revoke-sessions -user <e-mail> | -tenant <id> | -all\n  admin verify-audit [-chain <tenant id>|platform]   (checks the audit hash chains; exit 1 when one is broken)\n  admin vapid-keys   (make the key pair for notifications on devices; keep the private key secret)\n  admin reencrypt   (re-seal two-step secrets, AI keys and beneficiary lists with the current AI_KEY_ENCRYPTION_KEY)")
	os.Exit(2)
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "admin:", msg)
	os.Exit(1)
}
