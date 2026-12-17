package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

func renderIcon(size int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	s := float64(size)
	cx, cy := s/2.0, s/2.0
	rad := s * 0.44

	bgTop := color.NRGBA{R: 22, G: 84, B: 196, A: 255}
	bgBot := color.NRGBA{R: 13, G: 52, B: 132, A: 255}
	gold := color.NRGBA{R: 255, G: 205, B: 56, A: 255}
	white := color.NRGBA{R: 242, G: 246, B: 255, A: 255}

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			fx, fy := float64(x)+0.5, float64(y)+0.5
			// Rounded square badge
			rx := math.Max(math.Abs(fx-cx)-(rad-s*0.14), 0)
			ry := math.Max(math.Abs(fy-cy)-(rad-s*0.14), 0)
			dist := math.Hypot(rx, ry)
			if dist > s*0.14+0.6 {
				continue
			}
			alpha := uint8(255)
			if dist > s*0.14-0.6 {
				alpha = uint8(math.Max(0, math.Min(255, (s*0.14+0.6-dist)*210)))
			}
			t := float64(y) / s
			r := uint8(float64(bgTop.R)*(1-t) + float64(bgBot.R)*t)
			g := uint8(float64(bgTop.G)*(1-t) + float64(bgBot.G)*t)
			b := uint8(float64(bgTop.B)*(1-t) + float64(bgBot.B)*t)
			c := color.NRGBA{R: r, G: g, B: b, A: alpha}

			// Draw stylized DB cylinder rings in upper-left/center
			nx, ny := fx/s, fy/s
			if nx >= 0.22 && nx <= 0.72 {
				// 3 horizontal ellipses/bars for database disk icon
				if (ny >= 0.24 && ny <= 0.34) || (ny >= 0.42 && ny <= 0.50) || (ny >= 0.58 && ny <= 0.66) {
					c = white
				}
			}
			// Gold lightning accent bolt on bottom-right
			if nx >= 0.52 && nx <= 0.80 && ny >= 0.44 && ny <= 0.82 {
				slope := (nx - 0.64) + (ny-0.63)*0.45
				if math.Abs(slope) < 0.085 {
					c = gold
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func writeICO(path string, sizes []int) error {
	pngs := make([][]byte, len(sizes))
	for i, sz := range sizes {
		var buf bytes.Buffer
		if err := png.Encode(&buf, renderIcon(sz)); err != nil {
			return err
		}
		pngs[i] = buf.Bytes()
	}

	var out bytes.Buffer
	// ICONDIR: Reserved(2)=0, Type(2)=1 (ICO), Count(2)
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(sizes)))

	offset := 6 + 16*len(sizes)
	for i, sz := range sizes {
		w := uint8(sz)
		if sz >= 256 {
			w = 0
		}
		out.WriteByte(w)
		out.WriteByte(w)
		out.WriteByte(0) // ColorCount
		out.WriteByte(0) // Reserved
		_ = binary.Write(&out, binary.LittleEndian, uint16(1))               // Planes
		_ = binary.Write(&out, binary.LittleEndian, uint16(32))              // BitCount
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(pngs[i])))    // BytesInRes
		_ = binary.Write(&out, binary.LittleEndian, uint32(offset))          // ImageOffset
		offset += len(pngs[i])
	}
	for _, p := range pngs {
		out.Write(p)
	}
	return os.WriteFile(path, out.Bytes(), 0o644)
}

func main() {
	outDir := filepath.Join("build", "windows")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "mkdir: %v\n", err)
		os.Exit(1)
	}
	icoPath := filepath.Join(outDir, "icon.ico")
	if err := writeICO(icoPath, []int{16, 32, 48, 256}); err != nil {
		fmt.Fprintf(os.Stderr, "writeICO: %v\n", err)
		os.Exit(1)
	}
	for _, sz := range []int{16, 32, 48, 256} {
		var buf bytes.Buffer
		if err := png.Encode(&buf, renderIcon(sz)); err != nil {
			fmt.Fprintf(os.Stderr, "png encode %d: %v\n", sz, err)
			os.Exit(1)
		}
		if err := os.WriteFile(filepath.Join(outDir, fmt.Sprintf("icon-%d.png", sz)), buf.Bytes(), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write icon-%d.png: %v\n", sz, err)
			os.Exit(1)
		}
	}
	winresJSON := `{
  "RT_GROUP_ICON": {
    "APP": {
      "0000": [
        "icon-256.png",
        "icon-48.png",
        "icon-32.png",
        "icon-16.png"
      ]
    }
  },
  "RT_MANIFEST": {
    "#1": {
      "0409": "AzurSQL.exe.manifest"
    }
  },
  "RT_VERSION": {
    "#1": {
      "0000": {
        "fixed": {
          "file_version": "1.0.0.0",
          "product_version": "1.0.0.0"
        },
        "info": {
          "0409": {
            "CompanyName": "AzurSQL",
            "FileDescription": "AzurSQL — Portable Oracle IDE (Pure Go + Wails v2)",
            "FileVersion": "1.0.0.0",
            "InternalName": "AzurSQL",
            "OriginalFilename": "AzurSQL.exe",
            "ProductName": "AzurSQL",
            "ProductVersion": "1.0.0"
          }
        }
      }
    }
  }
}
`
	if err := os.WriteFile(filepath.Join(outDir, "winres.json"), []byte(winresJSON), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write winres.json: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Generated build/windows/icon.ico and build/windows/winres.json")
}
