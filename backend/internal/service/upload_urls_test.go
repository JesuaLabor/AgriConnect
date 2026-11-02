package service

import (
	"errors"
	"testing"

	"github.com/agriconnect/backend/internal/models"
)

func TestOnlyOwnUploadsAreAcceptedAsPictureAddresses(t *testing.T) {
	var u uploadURLs
	u.SetImagePrefixes("/uploads/", "https://cdn.example.ph/files/", "")
	for _, ok := range []string{"", "/uploads/1700_abc.png", "https://cdn.example.ph/files/x.jpg"} {
		if err := u.check(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"javascript:alert(1)", "https://evil.example/pixel.png", "//evil.example/pixel.png", "data:text/html,<script>alert(1)</script>",
		"data:image/svg+xml;base64,PHN2Zz4=", "https://cdn.example.ph.evil.example/files/x.jpg", "/uploads/../etc/passwd", "/uploads/", "/other/x.png",
		"/uploads/x.png\\evil", "/uploads/a b.png", "/uploads/\"onload=alert(1)",
	} {
		if err := u.check(bad); !errors.Is(err, ErrBadUploadURL) {
			t.Errorf("%q accepted", bad)
		}
	}
	// the zero value (a service nobody configured) is not permissive: it accepts this server's uploads only
	var zero uploadURLs
	if zero.check("https://evil.example/x.png") == nil || zero.check("/uploads/x.png") != nil {
		t.Error("the default policy is wrong")
	}
}

func TestPictureAddressesAreCheckedWhereTheyAreStored(t *testing.T) {
	e := newAuditEnv(t)
	evil := "https://evil.example/qr.png"
	farmer := e.approve(e.farmerA)

	if _, err := e.usrs.UpdateProfile(e.ctx, farmer.ID.Hex(), models.UpdateProfileRequest{GCashQrURL: &evil}); !errors.Is(err, ErrBadUploadURL) {
		t.Errorf("profile QR code: %v", err)
	}
	mine := "/uploads/qr.png"
	if _, err := e.usrs.UpdateProfile(e.ctx, farmer.ID.Hex(), models.UpdateProfileRequest{GCashQrURL: &mine}); err != nil {
		t.Errorf("an uploaded QR code: %v", err)
	}
	if _, err := e.prog.CreateProgram(e.ctx, e.staffA.ID.Hex(), models.CreateProgramRequest{Title: "T", Description: "d", Agency: "DA", Deadline: "2030-01-01", ImageUrl: evil}); !errors.Is(err, ErrBadUploadURL) {
		t.Errorf("program picture: %v", err)
	}
}
