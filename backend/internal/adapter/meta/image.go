package meta

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"net/http"
	"net/url"

	"golang.org/x/image/webp"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The photo types the store keeps (ADR 0024) and how Meta gets each.
const (
	typeJPEG = "image/jpeg"
	typePNG  = "image/png"
	typeWebP = "image/webp"

	// jpegQuality is the quality a WebP photo is re-encoded at: high enough
	// that Meta's own compression is the only visible one.
	jpegQuality = 90
	// maxImageBytes bounds a photo sent to Meta: the catalog's 10 MB, and a
	// JPEG made from a WebP stays under it.
	maxImageBytes = 10 << 20
)

// ErrBadImage means a photo is not a JPEG, PNG or WebP that decodes, or is
// larger than 10 MB. It matches shared.ErrInvalid; nothing was sent to Meta.
var ErrBadImage = fmt.Errorf("meta: the photo is not a JPEG, PNG or WebP of up to 10 MB: %w", shared.ErrInvalid)

type imagesResponse struct {
	Images map[string]struct {
		Hash string `json:"hash"`
	} `json:"images"`
}

// UploadImage sends POST /{act_id}/adimages with the photo's bytes in
// base64 (assumptions.go, check 18) and returns its hash. The type is read
// from the bytes, never from a name: JPEG and PNG go as they are, and a WebP
// photo is re-encoded as JPEG, which every placement takes (ADR 0043, phase
// 2). Meta names an image by its content, so uploading the same bytes again
// gives the same hash and the call is repeated once after an outage.
func (cl *Client) UploadImage(ctx context.Context, access appads.Secret, adAccountID string, img appads.Image) (string, error) {
	if adAccountID == "" {
		return "", missing("ad account id")
	}
	data, name, err := forMeta(img)
	if err != nil {
		return "", err
	}
	var out imagesResponse
	path := "/" + url.PathEscape(adAccountID) + "/adimages"
	form := url.Values{"bytes": {base64.StdEncoding.EncodeToString(data)}, "name": {name}}
	err = cl.do(ctx, call{method: http.MethodPost, path: path, form: form, token: access, out: &out, repeatable: true})
	if err != nil {
		return "", err
	}
	for _, im := range out.Images {
		if im.Hash != "" {
			return im.Hash, nil
		}
	}
	return "", fmt.Errorf("meta POST %s: %w: the answer has no image hash", path, appads.ErrMetaUnavailable)
}

// forMeta returns the bytes Meta gets for img and the file name to send:
// JPEG and PNG as they are, a WebP as JPEG.
func forMeta(img appads.Image) ([]byte, string, error) {
	if len(img.Data) == 0 || len(img.Data) > maxImageBytes {
		return nil, "", ErrBadImage
	}
	name := img.Name
	if name == "" {
		name = "foto"
	}
	switch http.DetectContentType(img.Data) {
	case typeJPEG:
		return img.Data, name + ".jpg", nil
	case typePNG:
		return img.Data, name + ".png", nil
	case typeWebP:
		out, err := webpToJPEG(img.Data)
		return out, name + ".jpg", err
	}
	return nil, "", ErrBadImage
}

// The largest WebP converted: far more than an ad shows, and a few hundred
// megabytes to decode at most.
const (
	maxWebPSide   = 8192
	maxWebPPixels = 25_000_000
)

// webpToJPEG decodes a WebP and encodes it as JPEG. JPEG has no
// transparency, so a photo with an alpha channel is laid on white first, as
// a page with a white background shows it.
// A WebP of a few kilobytes may declare a huge canvas, and decoding it
// would take gigabytes: the declared size is checked before decoding.
func webpToJPEG(data []byte) ([]byte, error) {
	cfg, err := webp.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadImage, err)
	}
	if cfg.Width > maxWebPSide || cfg.Height > maxWebPSide || cfg.Width*cfg.Height > maxWebPPixels {
		return nil, fmt.Errorf("%w: a WebP of %dx%d pixels", ErrBadImage, cfg.Width, cfg.Height)
	}
	src, err := webp.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadImage, err)
	}
	flat := image.NewRGBA(src.Bounds())
	draw.Draw(flat, flat.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), src, src.Bounds().Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, flat, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, fmt.Errorf("meta: encode the photo as JPEG: %w", err)
	}
	if out.Len() > maxImageBytes {
		return nil, ErrBadImage
	}
	return out.Bytes(), nil
}
