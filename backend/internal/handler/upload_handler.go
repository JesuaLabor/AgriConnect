package handler

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/agriconnect/backend/internal/media"
	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/scan"
	"github.com/agriconnect/backend/internal/storage"
)

// UploadHandler handles file and image upload endpoints.
type UploadHandler struct {
	storage storage.StorageService
	private *PrivateFileHandler
	scanner scan.Scanner
}

// SetScanner makes uploads of videos go through a malware scanner (pictures are decoded and written again, which already removes anything
// hidden in them). Without one nothing is scanned.
func (h *UploadHandler) SetScanner(s scan.Scanner) { h.scanner = s }

// SetPrivate adds the private-picture routes (payment proofs and QR codes) to this handler.
func (h *UploadHandler) SetPrivate(p *PrivateFileHandler) { h.private = p }

// PrivateUpload handles POST /api/files.
func (h *UploadHandler) PrivateUpload(w http.ResponseWriter, r *http.Request) { h.private.Upload(w, r) }

// PrivateServe handles GET /api/files/{id}.
func (h *UploadHandler) PrivateServe(w http.ResponseWriter, r *http.Request) { h.private.Serve(w, r) }

// NewUploadHandler creates a new UploadHandler.
func NewUploadHandler(storage storage.StorageService) *UploadHandler {
	return &UploadHandler{storage: storage}
}

// UploadImage handles POST /api/upload.
// Accepts multipart/form-data with "image", "file", or "photo" key.
func (h *UploadHandler) UploadImage(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	// Limit upload size to 60MB (supports images and videos)
	r.Body = http.MaxBytesReader(w, r.Body, 60<<20)

	file, header, err := r.FormFile("image")
	if err != nil {
		file, header, err = r.FormFile("video")
		if err != nil {
			file, header, err = r.FormFile("file")
			if err != nil {
				file, header, err = r.FormFile("photo")
				if err != nil {
					writeError(w, http.StatusBadRequest, "file is required (max 60MB)")
					return
				}
			}
		}
	}
	defer file.Close()

	// Validate extension
	ext := strings.ToLower(filepath.Ext(header.Filename))
	allowed := map[string]bool{
		".jpg":  true,
		".jpeg": true,
		".png":  true,
		".webp": true,
		".gif":  true,
		".mp4":  true,
		".webm": true,
		".mov":  true,
		".m4v":  true,
		".ogg":  true,
	}
	if !allowed[ext] {
		writeError(w, http.StatusBadRequest, "unsupported file type")
		return
	}

	// Verify the bytes match the claimed type; the extension alone is attacker-controlled.
	head := make([]byte, 512)
	n, _ := io.ReadFull(file, head)
	head = head[:n]
	if !matchesExt(ext, head) {
		writeError(w, http.StatusBadRequest, "file content does not match its type")
		return
	}
	if header.Size > maxImageBytes && !isVideoExt(ext) {
		writeError(w, http.StatusBadRequest, "image too large (max 10MB)")
		return
	}
	body := io.MultiReader(bytes.NewReader(head), file)

	// Detect MIME content type from extension
	contentType := "application/octet-stream"
	fileType := "image"
	switch ext {
	case ".png":
		contentType = "image/png"
		fileType = "image"
	case ".webp":
		contentType = "image/webp"
		fileType = "image"
	case ".gif":
		contentType = "image/gif"
		fileType = "image"
	case ".jpg", ".jpeg":
		contentType = "image/jpeg"
		fileType = "image"
	case ".mp4", ".m4v":
		contentType = "video/mp4"
		fileType = "video"
	case ".webm":
		contentType = "video/webm"
		fileType = "video"
	case ".mov":
		contentType = "video/quicktime"
		fileType = "video"
	case ".ogg":
		contentType = "video/ogg"
		fileType = "video"
	}

	// A picture is decoded and written out again, which removes camera metadata (location included), comments and anything hidden
	// in the file, and refuses decompression bombs. (A video keeps its metadata: stripping it needs a media tool.)
	if fileType == "image" {
		clean, err := media.Clean(ext, io.LimitReader(body, maxImageBytes+1))
		if err != nil {
			writeError(w, http.StatusBadRequest, "the file is not a valid picture, or it is too large")
			return
		}
		body, ext, contentType = bytes.NewReader(clean.Data), clean.Ext, clean.ContentType
	}

	// A video is checked for malware before it is kept. The scanner needs the whole file, so it is read once (60 MB at most); if the
	// scanner cannot answer, the upload is refused rather than kept unchecked.
	if fileType == "video" && h.scanner != nil {
		data, err := io.ReadAll(body)
		if err != nil {
			writeError(w, http.StatusBadRequest, "the file could not be read")
			return
		}
		if err := h.scanner.Scan(r.Context(), data); err != nil {
			switch {
			case errors.Is(err, scan.ErrInfected):
				writeError(w, http.StatusUnprocessableEntity, scan.ErrInfected.Error())
			default:
				writeError(w, http.StatusServiceUnavailable, scan.ErrUnavailable.Error())
			}
			return
		}
		body = bytes.NewReader(data)
	}

	// A random name: not guessable from the user or the time, and nothing the client sent is in it.
	var rnd [16]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to upload file")
		return
	}
	filename := hex.EncodeToString(rnd[:]) + ext

	// Upload via storage service (local disk or Cloudflare R2)
	url, err := h.storage.Upload(r.Context(), filename, contentType, body)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to upload file")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"url":      url,
		"filename": filename,
		"fileType": fileType,
	})
}

const maxImageBytes = 10 << 20

func isVideoExt(ext string) bool {
	switch ext {
	case ".mp4", ".m4v", ".mov", ".webm", ".ogg":
		return true
	}
	return false
}

// matchesExt reports whether the leading bytes look like the file type the extension claims.
func matchesExt(ext string, head []byte) bool {
	sniffed := http.DetectContentType(head)
	switch ext {
	case ".jpg", ".jpeg":
		return sniffed == "image/jpeg"
	case ".png":
		return sniffed == "image/png"
	case ".gif":
		return sniffed == "image/gif"
	case ".webp":
		return sniffed == "image/webp"
	case ".webm":
		return sniffed == "video/webm"
	case ".ogg":
		return sniffed == "application/ogg"
	case ".mp4", ".m4v", ".mov":
		return len(head) >= 12 && string(head[4:8]) == "ftyp"
	}
	return false
}
