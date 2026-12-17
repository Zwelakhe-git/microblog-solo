package config

import "path/filepath"

const (
	MaxAvatarSize      = 5 << 20   // 5 MB in bytes
	MaxImageSize       = 10 << 20  // 10 MB
	MaxVideoSize       = 100 << 20 // 100 MB
	MaxPostAttachments = 4
)

var AllowedImageTypes = []string{"image/jpeg", "image/png", "image/webp"}
var AllowedVideoTypes = []string{"video/mp4", "video/webm"}
var Extensions = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"video/mp4":  ".mp4",
	"video/webm": ".webm",
}
var BaseDir string = filepath.Join("..")
var UploadsDir string = filepath.Join(BaseDir, "uploads")
var UploadsUrlPrefix string = "/uploads/"
