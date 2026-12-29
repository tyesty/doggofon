package vision

import (
	"bytes"
	"image"
	"image/jpeg"
)

// JPEG turns a picture of FrameSize bytes into one for people, without the padding.
func JPEG(frame []byte) ([]byte, error) {
	b := picture(frame)
	x0, y0 := int(b.X0*Size+0.5), int(b.Y0*Size+0.5)
	img := image.NewRGBA(image.Rect(0, 0, int(b.X1*Size+0.5)-x0, int(b.Y1*Size+0.5)-y0))
	for y := range img.Rect.Dy() {
		from, to := frame[((y+y0)*Size+x0)*3:], img.Pix[y*img.Stride:]
		for x := range img.Rect.Dx() {
			to[x*4], to[x*4+1], to[x*4+2], to[x*4+3] = from[x*3+2], from[x*3+1], from[x*3], 0xff
		}
	}
	var out bytes.Buffer
	err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 70})
	return out.Bytes(), err
}
