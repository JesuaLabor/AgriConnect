package storage

import (
	"context"
	"crypto/sha1" // #nosec G505 -- Cloudinary's upload signature is defined as SHA-1
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// CloudinaryStorage uploads files to Cloudinary through its signed REST API (no SDK needed).
type CloudinaryStorage struct {
	cloud, key, secret string
	baseURL            string // overridable for tests
	client             *http.Client
}

// NewCloudinaryStorage creates a Cloudinary storage service.
func NewCloudinaryStorage(cloud, key, secret string) *CloudinaryStorage {
	return &CloudinaryStorage{
		cloud: cloud, key: key, secret: secret,
		baseURL: "https://api.cloudinary.com/v1_1/" + cloud,
		client:  &http.Client{Timeout: 5 * time.Minute},
	}
}

// sign returns the Cloudinary signature: sha1 of the sorted "k=v&..." params followed by the API secret.
func (s *CloudinaryStorage) sign(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	// insertion sort: at most a handful of keys
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + params[k]
	}
	// nosemgrep: go.lang.security.audit.crypto.use_of_weak_crypto.use-of-sha1 -- Cloudinary's signature is defined as SHA-1
	sum := sha1.Sum([]byte(strings.Join(parts, "&") + s.secret)) // #nosec G401 -- SHA-1 is what the Cloudinary API requires
	return hex.EncodeToString(sum[:])
}

// Upload sends the file to Cloudinary and returns its secure HTTPS URL.
func (s *CloudinaryStorage) Upload(ctx context.Context, filename, _ string, reader io.Reader) (string, error) {
	publicID := strings.TrimSuffix(filename, pathExt(filename))
	params := map[string]string{"public_id": publicID, "timestamp": strconv.FormatInt(time.Now().Unix(), 10)}

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		// a failed field aborts the whole upload (the pipe is closed with the error), instead of sending a body without a signature
		var err error
		for k, v := range params {
			if err == nil {
				err = mw.WriteField(k, v)
			}
		}
		if err == nil {
			err = mw.WriteField("api_key", s.key)
		}
		if err == nil {
			err = mw.WriteField("signature", s.sign(params))
		}
		var part io.Writer
		if err == nil {
			part, err = mw.CreateFormFile("file", filename)
		}
		if err == nil {
			_, err = io.Copy(part, reader)
		}
		if err == nil {
			err = mw.Close()
		}
		_ = pw.CloseWithError(err)
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/auto/upload", pr)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := s.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("cloudinary upload: %w", err)
	}
	defer resp.Body.Close()

	var out struct {
		SecureURL string `json:"secure_url"`
		Error     struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != http.StatusOK || out.SecureURL == "" {
		return "", fmt.Errorf("cloudinary upload failed (%d): %s", resp.StatusCode, out.Error.Message)
	}
	return out.SecureURL, nil
}

// Delete removes an uploaded image by filename. shortcut: images only (videos need resource_type=video); nothing calls Delete today.
func (s *CloudinaryStorage) Delete(ctx context.Context, filename string) error {
	params := map[string]string{"public_id": strings.TrimSuffix(filename, pathExt(filename)), "timestamp": strconv.FormatInt(time.Now().Unix(), 10)}
	form := url.Values{"api_key": {s.key}, "signature": {s.sign(params)}}
	for k, v := range params {
		form.Set(k, v)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.baseURL+"/image/destroy", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("cloudinary delete: %w", err)
	}
	_ = resp.Body.Close()
	return nil
}

func pathExt(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i:]
	}
	return ""
}
