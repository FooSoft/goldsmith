package thumbnail

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.foosoft.net/goldsmith"
)

func Test(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	plugin := New()
	for range 2 {
		gs := goldsmith.Goldsmith{CacheDir: filepath.Join(root, "cache")}
		if errs := gs.Begin("testdata/source").Chain(plugin).End(target); len(errs) > 0 {
			t.Fatal(errs)
		}
		for _, name := range []string{"image_1.png", "image_2.jpg", "image_1-thumb.png", "image_2-thumb.png"} {
			actual, err := os.ReadFile(filepath.Join(target, name))
			if err != nil {
				t.Fatal(err)
			}
			expected, err := os.ReadFile(filepath.Join("testdata/reference", name))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(name, "-thumb") {
				if !bytes.Equal(actual, expected) {
					t.Errorf("source image %s changed", name)
				}
				continue
			}
			a, err := png.Decode(bytes.NewReader(actual))
			if err != nil {
				t.Fatal(err)
			}
			b, err := png.Decode(bytes.NewReader(expected))
			if err != nil {
				t.Fatal(err)
			}
			if a.Bounds() != b.Bounds() {
				t.Fatalf("%s bounds: got %v, want %v", name, a.Bounds(), b.Bounds())
			}
			// Compare pixels instead of PNG compression bytes. JPEG decoding
			// can vary by one color level between Go toolchains/architectures.
			tolerance := 0
			if name == "image_2-thumb.png" {
				tolerance = 1
			}
			for y := 0; y < a.Bounds().Dy(); y++ {
				for x := 0; x < a.Bounds().Dx(); x++ {
					got := color.NRGBAModel.Convert(a.At(x, y)).(color.NRGBA)
					want := color.NRGBAModel.Convert(b.At(x, y)).(color.NRGBA)
					for i, delta := range []int{int(got.R) - int(want.R), int(got.G) - int(want.G), int(got.B) - int(want.B), int(got.A) - int(want.A)} {
						if delta < -tolerance || delta > tolerance {
							t.Fatalf("%s pixel (%d,%d) channel %d: got %v, want %v", name, x, y, i, got, want)
						}
					}
				}
			}
		}
	}
}

func TestThumbnailStylesAndFormats(t *testing.T) {
	context := new(goldsmith.Context)
	img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			img.Set(x, y, color.NRGBA{R: 255, A: 255})
		}
	}
	var input bytes.Buffer
	if err := png.Encode(&input, img); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		style Style
		ext   string
		want  image.Rectangle
	}{
		{"fit", Fit, ".png", image.Rect(0, 0, 10, 5)},
		{"crop", Crop, ".jpg", image.Rect(0, 0, 10, 10)},
		{"pad", Pad, ".gif", image.Rect(0, 0, 10, 10)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, err := context.CreateFileFromReader("input.png", bytes.NewReader(input.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			file.SetProp("title", "picture")
			output, err := New().Size(10).Style(tc.style).Color(color.White).thumbnail(context, file, "thumb"+tc.ext)
			if err != nil {
				t.Fatal(err)
			}
			if output.PropOrDef("title", "") != "picture" {
				t.Fatal("thumbnail lost metadata")
			}
			data, err := io.ReadAll(output)
			if err != nil {
				t.Fatal(err)
			}
			result, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if result.Bounds() != tc.want {
				t.Fatalf("got %v, want %v", result.Bounds(), tc.want)
			}
			if tc.style == Pad {
				if r, g, b, a := result.At(0, 0).RGBA(); r != 0xffff || g != 0xffff || b != 0xffff || a != 0xffff {
					t.Fatal("padding color was not applied")
				}
			}
		})
	}
}

func TestUnsupportedThumbnailFormatReturnsError(t *testing.T) {
	context := new(goldsmith.Context)
	file, err := context.CreateFileFromReader("input.png", strings.NewReader("not decoded"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New().thumbnail(context, file, "thumb.bmp"); err == nil || !strings.Contains(err.Error(), "unsupported image format") {
		t.Fatalf("got error %v, want an unsupported format error", err)
	}
}

func TestNamerControlsThumbnailPaths(t *testing.T) {
	target := filepath.Join(t.TempDir(), "target")
	namer := func(path string, size int) string {
		if path == "image_2.jpg" {
			return ""
		}
		return fmt.Sprintf("thumbs/%d/%s", size, path)
	}
	var gs goldsmith.Goldsmith
	if errs := gs.Begin("testdata/source").Chain(New().Size(16).Namer(namer)).End(target); len(errs) > 0 {
		t.Fatal(errs)
	}

	var outputs []string
	err := filepath.WalkDir(target, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			rel, _ := filepath.Rel(target, path)
			outputs = append(outputs, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"image_1.png", "image_2.jpg", "thumbs/16/image_1.png"}; !slices.Equal(outputs, want) {
		t.Fatalf("got outputs %v, want %v", outputs, want)
	}
}

func TestRejectsInvalidConfiguration(t *testing.T) {
	if err := New().Size(0).Initialize(new(goldsmith.Context)); err == nil {
		t.Fatal("zero thumbnail size was accepted")
	}
	if err := New().Namer(nil).Initialize(new(goldsmith.Context)); err == nil {
		t.Fatal("nil thumbnail namer was accepted")
	}
	if err := New().Style(Style(99)).Initialize(new(goldsmith.Context)); err == nil {
		t.Fatal("invalid thumbnail style was accepted")
	}
	if err := New().Style(Pad).Color(nil).Initialize(new(goldsmith.Context)); err == nil {
		t.Fatal("nil thumbnail padding color was accepted")
	}
}

func TestCachedThumbnailTracksSize(t *testing.T) {
	root := t.TempDir()
	for _, size := range []int{16, 32} {
		gs := goldsmith.Goldsmith{CacheDir: filepath.Join(root, "cache")}
		target := filepath.Join(root, "target")
		if errs := gs.Begin("testdata/source").Chain(New().Size(size)).End(target); len(errs) > 0 {
			t.Fatal(errs)
		}
		file, err := os.Open(filepath.Join(target, "image_1-thumb.png"))
		if err != nil {
			t.Fatal(err)
		}
		config, err := png.DecodeConfig(file)
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
		if max(config.Width, config.Height) != size {
			t.Fatalf("cached thumbnail: got %dx%d, want maximum dimension %d", config.Width, config.Height, size)
		}
	}
}
