package share

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"time"
)

var endpoint = "https://api.imgbb.com/1/upload"

// Upload sends the picture to imgbb and returns its link. No expiration is
// set, so imgbb keeps it until the owner deletes it.
func Upload(path, key string) (string, error) {
	img, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err := errors.Join(w.WriteField("image", base64.StdEncoding.EncodeToString(img)), w.Close()); err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 60 * time.Second}
	res, err := client.Post(endpoint+"?key="+url.QueryEscape(key), w.FormDataContentType(), &body)
	if err != nil {
		// The error text includes the URL, which holds the key.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return "", fmt.Errorf("upload failed: %w", err)
	}
	defer res.Body.Close()
	var out struct {
		Data struct {
			URL string `json:"url_viewer"`
		} `json:"data"`
		Success bool `json:"success"`
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if json.Unmarshal(b, &out) != nil || !out.Success || out.Data.URL == "" {
		return "", fmt.Errorf("imgbb rejected the upload (HTTP %d)", res.StatusCode)
	}
	return out.Data.URL, nil
}
