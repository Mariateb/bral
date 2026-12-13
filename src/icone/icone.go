// Package icone dessine l'icône de bral (un « b » blanc sur un carré arrondi bleu)
// et la produit aux formats PNG et ICO, sans fichier image externe.
package icone

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
)

// Tailles incluses dans le fichier .ico et dans l'exe.
var Sizes = []int{16, 24, 32, 48, 64, 128, 256}

// inside dit si le point (x, y), en fraction de la taille, est dans le fond (1) ou la lettre (2).
func inside(x, y float64) int {
	// Carré arrondi.
	const m, r = 0.04, 0.22
	cx, cy := math.Max(math.Abs(x-0.5)-(0.5-m-r), 0), math.Max(math.Abs(y-0.5)-(0.5-m-r), 0)
	if math.Hypot(cx, cy) > r {
		return 0
	}
	// Lettre « b » : un fût et une panse.
	if x >= 0.28 && x <= 0.40 && y >= 0.18 && y <= 0.80 {
		return 2
	}
	d := math.Hypot(x-0.53, y-0.585)
	if d <= 0.215 && d >= 0.095 {
		return 2
	}
	return 1
}

// Draw renvoie l'icône en RGBA à la taille demandée (lissage par suréchantillonnage 4×4).
func Draw(size int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const ss = 4
	top, bottom := [3]float64{0x55, 0x86, 0xf5}, [3]float64{0x2c, 0x58, 0xc8}
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var bg, fg int
			for j := 0; j < ss; j++ {
				for i := 0; i < ss; i++ {
					switch inside((float64(px)+(float64(i)+0.5)/ss)/float64(size), (float64(py)+(float64(j)+0.5)/ss)/float64(size)) {
					case 1:
						bg++
					case 2:
						fg++
					}
				}
			}
			cover := bg + fg
			if cover == 0 {
				continue
			}
			t := float64(py) / float64(size)
			var c [3]float64
			for k := range c {
				blue := top[k]*(1-t) + bottom[k]*t
				c[k] = (blue*float64(bg) + 255*float64(fg)) / float64(cover)
			}
			img.SetNRGBA(px, py, color.NRGBA{uint8(c[0]), uint8(c[1]), uint8(c[2]), uint8(255 * cover / (ss * ss))})
		}
	}
	return img
}

func PNG(size int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, Draw(size))
	return b.Bytes()
}

// ICO renvoie un fichier .ico (images PNG, format accepté depuis Windows Vista).
func ICO() []byte {
	var head, data bytes.Buffer
	binary.Write(&head, binary.LittleEndian, [3]uint16{0, 1, uint16(len(Sizes))})
	offset := 6 + 16*len(Sizes)
	for _, s := range Sizes {
		p := PNG(s)
		binary.Write(&head, binary.LittleEndian, struct {
			W, H, Colors, Reserved uint8
			Planes, Bits           uint16
			Size, Offset           uint32
		}{uint8(s % 256), uint8(s % 256), 0, 0, 1, 32, uint32(len(p)), uint32(offset)})
		data.Write(p)
		offset += len(p)
	}
	return append(head.Bytes(), data.Bytes()...)
}
