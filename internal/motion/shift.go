package motion

// Shift tells how far the camera turned between two frames, in shares of the picture: to the right
// and down are positive. It is not ok when the pictures do not fit together or share too little:
// small corners fit anywhere.
func Shift(before, after []byte) (x, y float64, ok bool) {
	const f = 4 // first roughly, on a small copy
	a, b := shrink(before, f), shrink(after, f)
	w, h := Width/f, Height/f
	bx, by, _ := fit(a, b, w, h, 0, 0, w/2, h/2, 1)
	bx, by, best := fit(before, after, Width, Height, bx*f, by*f, f, f, 2)
	// Compared with pictures that have nothing to do with each other.
	if best > 0.6*spread(before) {
		return 0, 0, false
	}
	return float64(bx) / Width, float64(by) / Height, true
}

// fit looks for the shift around cx, cy at which the two pictures differ least.
func fit(a, b []byte, w, h, cx, cy, rx, ry, step int) (bx, by int, best float64) {
	best = 1e9
	for dy := max(cy-ry, -h*4/5); dy <= min(cy+ry, h*4/5); dy++ {
		for dx := max(cx-rx, -w*4/5); dx <= min(cx+rx, w*4/5); dx++ {
			// The camera adapts to the light, so only differences from the common level count.
			// The middle one of all differences, so somebody who walks by does not count.
			var all [511]int
			n := 0
			for y := max(0, -dy); y < min(h, h-dy); y += step {
				for x := max(0, -dx); x < min(w, w-dx); x += step {
					all[int(a[(y+dy)*w+x+dx])-int(b[y*w+x])+255]++
					n++
				}
			}
			if n*step*step < w*h/3 {
				continue
			}
			level, below := -255, all[0]
			for below <= n/2 {
				level++
				below += all[level+255]
			}
			sum := 0
			for y := max(0, -dy); y < min(h, h-dy); y += step {
				for x := max(0, -dx); x < min(w, w-dx); x += step {
					d := int(a[(y+dy)*w+x+dx]) - int(b[y*w+x]) - level
					// What moves in the picture must not outweigh the rest.
					sum += min(max(d, -d), 40)
				}
			}
			// The less they overlap, the easier they fit by chance.
			lost := 1 - float64(n*step*step)/float64(w*h)
			if v := (float64(sum)/float64(n) + 0.5) * (1 + lost); v < best {
				bx, by, best = dx, dy, v
			}
		}
	}
	return bx, by, best
}

func shrink(p []byte, f int) []byte {
	w, h := Width/f, Height/f
	out := make([]byte, w*h)
	for y := range h {
		for x := range w {
			sum := 0
			for j := range f {
				for i := range f {
					sum += int(p[(y*f+j)*Width+x*f+i])
				}
			}
			out[y*w+x] = byte(sum / (f * f))
		}
	}
	return out
}

func mean(p []byte) int {
	sum := 0
	for _, v := range p {
		sum += int(v)
	}
	return sum / len(p)
}

func spread(p []byte) float64 {
	m, sum := mean(p), 0
	for _, v := range p {
		d := int(v) - m
		sum += max(d, -d)
	}
	return float64(sum) / float64(len(p))
}
