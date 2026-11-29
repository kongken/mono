// Package files is filesrv's core: upload reservation, content validation,
// claims and the physical cleanup queue. It knows nothing about gRPC or HTTP.
package files

import (
	"fmt"
	"time"

	"github.com/kongken/mono/internal/filesrv/imaging"
)

// Policy is the per-namespace rule set. A namespace is the business service that
// owns the files (tripmap, timeline); policies come from configuration, with the
// built-in defaults below for the namespaces that exist today.
type Policy struct {
	AllowedMIME map[string]bool
	MaxBytes    int64
	// MaxSide and MaxPixels bound image dimensions before pixels are allocated.
	MaxSide   int
	MaxPixels int64
	// Reencode rewrites images as metadata-free JPEG; Thumbnail also stores a preview.
	Reencode      bool
	Thumbnail     bool
	ThumbnailSide int
	UploadTTL     time.Duration
	DownloadTTL   time.Duration
	// IssueLimitPerHour caps new reservations per caller in this namespace.
	IssueLimitPerHour int
}

// Override changes selected values of a namespace policy; zero values keep the default.
type Override struct {
	AllowedMIME       []string      `yaml:"allowed_mime"`
	MaxBytes          int64         `yaml:"max_bytes"`
	MaxSide           int           `yaml:"max_side"`
	MaxPixels         int64         `yaml:"max_pixels"`
	Reencode          *bool         `yaml:"reencode"`
	Thumbnail         *bool         `yaml:"thumbnail"`
	ThumbnailSide     int           `yaml:"thumbnail_side"`
	IssueLimitPerHour int           `yaml:"issue_limit_per_hour"`
	UploadTTL         time.Duration `yaml:"upload_ttl"`
	DownloadTTL       time.Duration `yaml:"download_ttl"`
}

func photoAndPDF() Policy {
	return Policy{
		AllowedMIME: map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true, "application/pdf": true},
		MaxBytes:    10 << 20, MaxSide: 8000, MaxPixels: 24_000_000,
		Reencode: true, Thumbnail: true, ThumbnailSide: 480,
		UploadTTL: 10 * time.Minute, DownloadTTL: 5 * time.Minute, IssueLimitPerHour: 60,
	}
}

// Policies maps namespace to policy.
type Policies map[string]Policy

// DefaultPolicies are the built-in namespaces.
func DefaultPolicies() Policies {
	timeline := photoAndPDF()
	timeline.IssueLimitPerHour = 120
	return Policies{"tripmap": photoAndPDF(), "timeline": timeline}
}

// WithOverrides applies configuration. An override for a namespace without a
// built-in policy starts from the photo-and-PDF defaults.
func (p Policies) WithOverrides(overrides map[string]Override) (Policies, error) {
	out := Policies{}
	for name, policy := range p {
		out[name] = policy
	}
	for name, o := range overrides {
		policy, ok := out[name]
		if !ok {
			policy = photoAndPDF()
		}
		if o.MaxBytes < 0 || o.MaxSide < 0 || o.MaxPixels < 0 || o.ThumbnailSide < 0 ||
			o.IssueLimitPerHour < 0 || o.UploadTTL < 0 || o.DownloadTTL < 0 {
			return nil, fmt.Errorf("namespace %q: negative limits are not allowed", name)
		}
		if o.AllowedMIME != nil {
			defaults := photoAndPDF().AllowedMIME
			policy.AllowedMIME = make(map[string]bool, len(o.AllowedMIME))
			if len(o.AllowedMIME) == 0 {
				return nil, fmt.Errorf("namespace %q: allowed_mime must contain at least one type", name)
			}
			for _, mime := range o.AllowedMIME {
				if !defaults[mime] {
					return nil, fmt.Errorf("namespace %q: unsupported MIME type %q", name, mime)
				}
				policy.AllowedMIME[mime] = true
			}
		}
		if o.MaxBytes > 0 {
			policy.MaxBytes = o.MaxBytes
		}
		if o.MaxSide > 0 {
			policy.MaxSide = o.MaxSide
		}
		if o.MaxPixels > 0 {
			policy.MaxPixels = o.MaxPixels
		}
		if o.Reencode != nil {
			policy.Reencode = *o.Reencode
		}
		if o.Thumbnail != nil {
			policy.Thumbnail = *o.Thumbnail
		}
		if o.ThumbnailSide > 0 {
			policy.ThumbnailSide = o.ThumbnailSide
		}
		if o.IssueLimitPerHour > 0 {
			policy.IssueLimitPerHour = o.IssueLimitPerHour
		}
		if o.UploadTTL > 0 {
			policy.UploadTTL = o.UploadTTL
		}
		if o.DownloadTTL > 0 {
			policy.DownloadTTL = o.DownloadTTL
		}
		out[name] = policy
	}
	return out, nil
}

func (p Policy) limits() imaging.Limits {
	return imaging.Limits{MaxBytes: p.MaxBytes, MaxSide: p.MaxSide, MaxPixels: p.MaxPixels, Reencode: p.Reencode, Thumbnail: p.Thumbnail, ThumbnailSide: p.ThumbnailSide}
}
