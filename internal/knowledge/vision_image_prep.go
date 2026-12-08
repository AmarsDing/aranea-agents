package knowledge

import (
	"bytes"
	"image"
	"image/jpeg"
	_ "image/png" // 解码 png
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // 解码 webp
)

// visionMaxSide 送入视觉模型前的长边上限（像素）。截图常见 2000–4000px，
// 视觉编码的 token 数随像素数增长，缩到 1600px 足够识别界面文字，单张耗时明显下降。
const visionMaxSide = 1600

// prepareVisionImage 长边超过上限的图片等比缩小并转为 JPEG（质量 85）；
// 解码失败或本来就小的图片原样返回，交给模型自己处理。
func prepareVisionImage(raw []byte, format string) ([]byte, string) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (cfg.Width <= visionMaxSide && cfg.Height <= visionMaxSide) {
		return raw, format
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return raw, format
	}
	w, h := cfg.Width, cfg.Height
	if w >= h {
		h = h * visionMaxSide / w
		w = visionMaxSide
	} else {
		w = w * visionMaxSide / h
		h = visionMaxSide
	}
	if w < 1 || h < 1 {
		return raw, format
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
		return raw, format
	}
	if buf.Len() >= len(raw) && !strings.EqualFold(format, "webp") {
		return raw, format // 缩小后反而更大（极少见）：保留原图
	}
	return buf.Bytes(), "jpeg"
}
