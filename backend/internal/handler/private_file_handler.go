package handler

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/media"
	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/privatefile"
	"github.com/agriconnect/backend/internal/scan"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// PrivateFileHandler uploads and opens payment proofs and payment QR codes. They are not in the public /uploads folder.
type PrivateFileHandler struct {
	svc     *service.PrivateFileService
	scanner scan.Scanner
}

// SetScanner makes PDFs go through the malware scanner (pictures are decoded and written again, which already removes anything hidden).
func (h *PrivateFileHandler) SetScanner(s scan.Scanner) { h.scanner = s }

// NewPrivateFileHandler creates a PrivateFileHandler.
func NewPrivateFileHandler(svc *service.PrivateFileService) *PrivateFileHandler {
	return &PrivateFileHandler{svc: svc}
}

// Upload handles POST /api/files: multipart "file" (a picture) and "kind" (payment_proof or payment_qr). Only farmers, buyers and suppliers
// pay and get paid. The answer's url is a signed link for showing the picture now; a record stores it back and the server drops the signature.
func (h *PrivateFileHandler) Upload(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	switch models.Role(middleware.GetRole(r.Context())) {
	case models.RoleFarmer, models.RoleBuyer, models.RoleSupplier:
	default:
		writeError(w, http.StatusForbidden, "only farmers, buyers and suppliers upload payment pictures")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxImageBytes+1<<20)
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "a picture is required (max 10MB)")
		return
	}
	defer file.Close()
	kind := r.FormValue("kind")
	if kind != service.KindPaymentProof && kind != service.KindPaymentQR && kind != service.KindFarmEvidence && kind != service.KindRSBSACard {
		writeError(w, http.StatusBadRequest, "kind must be payment_proof, payment_qr, farm_evidence or rsbsa_card")
		return
	}
	if kind == service.KindFarmEvidence && models.Role(middleware.GetRole(r.Context())) != models.RoleFarmer {
		writeError(w, http.StatusForbidden, "only farmers attach files to a farm")
		return
	}
	if kind == service.KindRSBSACard && models.Role(middleware.GetRole(r.Context())) != models.RoleFarmer {
		writeError(w, http.StatusForbidden, "only farmers attach an RSBSA card to an application")
		return
	}
	ext := strings.ToLower(filepath.Ext(header.Filename))
	pdf := ext == ".pdf" && kind == service.KindFarmEvidence // a document is only ever accepted as farm evidence
	if !pdf && ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" && ext != ".gif" {
		writeError(w, http.StatusBadRequest, "unsupported file type")
		return
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(file, head)
	var clean *media.Result
	if pdf {
		if http.DetectContentType(head[:n]) != "application/pdf" {
			writeError(w, http.StatusBadRequest, "file content does not match its type")
			return
		}
		data, rerr := io.ReadAll(io.LimitReader(io.MultiReader(bytes.NewReader(head[:n]), file), maxImageBytes+1))
		if rerr != nil || len(data) > maxImageBytes {
			writeError(w, http.StatusBadRequest, "the document is too large (max 10MB)")
			return
		}
		// A PDF is kept as it came, so it is checked for malware first; if the scanner cannot answer, nothing is kept unchecked.
		if h.scanner != nil {
			if serr := h.scanner.Scan(r.Context(), data); serr != nil {
				if errors.Is(serr, scan.ErrInfected) {
					writeError(w, http.StatusUnprocessableEntity, scan.ErrInfected.Error())
				} else {
					writeError(w, http.StatusServiceUnavailable, scan.ErrUnavailable.Error())
				}
				return
			}
		}
		clean = &media.Result{ContentType: "application/pdf", Data: data}
	} else {
		if !matchesExt(ext, head[:n]) {
			writeError(w, http.StatusBadRequest, "file content does not match its type")
			return
		}
		// Decoded and written out again: no metadata (location), no hidden data, no decompression bombs.
		c, cerr := media.Clean(ext, io.LimitReader(io.MultiReader(bytes.NewReader(head[:n]), file), maxImageBytes+1))
		if cerr != nil {
			writeError(w, http.StatusBadRequest, "the file is not a valid picture, or it is too large")
			return
		}
		clean = c
	}
	owner, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	plain, err := h.svc.Save(r.Context(), owner, kind, clean.ContentType, clean.Data)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save the picture")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"url": privatefile.Sign(plain)})
}

// Serve handles GET /api/files/{id}?exp=&sig=. The signed link is the credential: it was put into an answer that only the people who may
// see the record receive, and it works for thirty minutes. Every failure (no signature, wrong, expired, no such file) answers the same 404.
func (h *PrivateFileHandler) Serve(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	q := r.URL.Query()
	if !privatefile.Verify(id, q.Get("exp"), q.Get("sig"), time.Now()) {
		http.NotFound(w, r)
		return
	}
	contentType, data, err := h.svc.Open(r.Context(), id)
	if err != nil || !(pictureTypes[contentType] || contentType == "application/pdf") { // a missing or damaged file looks like any other 404; scriptable types (SVG) are never served
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	if contentType == "application/pdf" {
		w.Header().Set("Content-Disposition", `attachment; filename="document.pdf"`) // a document is downloaded, never rendered in our origin
	} else {
		w.Header().Set("Content-Disposition", "inline")
	}
	w.Header().Set("Cache-Control", "private, no-store")
	// #nosec G705 -- the bytes are a picture this API decoded and wrote itself (media.Clean), served with a fixed picture type, nosniff and a CSP of default-src 'none'
	_, _ = w.Write(data)
}

// pictureTypes are the only types a private picture is ever served as.
var pictureTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true}
