package tui

import (
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

type imageGallery struct {
	dir     string
	entries []os.DirEntry
	pos     int
	note    string
}

type imageListing struct{ owner, page *imageGallery }

// Keep a small sample of the staged bytes so that reviewing a draft never
// reopens the source path or reads the clipboard a second time.
func makeThumbnail(src image.Image) *image.RGBA {
	b := src.Bounds()
	scale := max(float64(b.Dx())/80, float64(b.Dy())/48, 1)
	w, h := max(1, int(float64(b.Dx())/scale)), max(1, int(float64(b.Dy())/scale))
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			out.Set(x, y, src.At(b.Min.X+x*b.Dx()/w, b.Min.Y+y*b.Dy()/h))
		}
	}
	return out
}

func previewRows(im *image.RGBA, width, height int) []string {
	if im == nil || width < 1 || height < 1 {
		return nil
	}
	w, h := im.Bounds().Dx(), im.Bounds().Dy()
	scale := max(float64(w)/float64(width), float64(h)/float64(2*height), 1)
	nx, ny := max(1, int(float64(w)/scale)), max(1, int(float64(h)/scale))
	colorAt := func(x, y int) lipgloss.Color {
		c := im.RGBAAt(x*w/nx, min(ny-1, y)*h/ny)
		return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B))
	}
	var rows []string
	for y := 0; y < ny; y += 2 {
		var line strings.Builder
		for x := range nx {
			line.WriteString(lipgloss.NewStyle().Foreground(colorAt(x, y)).Background(colorAt(x, y+1)).Render("▀"))
		}
		rows = append(rows, line.String())
	}
	return rows
}

const imageRemovedStatus = "Image removed"

func (m *AppModel) removeNumber(i int) {
	m.images = slices.Delete(m.images, i, i+1)
	if len(m.images) == 0 {
		m.imageTarget = ""
	}
	m.status = m.status.SetText(imageRemovedStatus)
}

func (m AppModel) browseImages(dir string) (AppModel, tea.Cmd) {
	owner := &imageGallery{dir: dir, note: "Reading directory…"}
	m.gallery = owner
	ws := m.projectDir()
	return m, func() tea.Msg {
		page := &imageGallery{dir: dir, note: "Cannot read this directory"}
		result := imageListing{owner, page}
		root, err := os.OpenRoot(ws)
		if err != nil {
			return result
		}
		defer root.Close()
		d, err := root.Open(dir)
		if err != nil {
			return result
		}
		defer d.Close()
		entries, err := d.ReadDir(4097)
		if err != nil && err != io.EOF {
			return result
		}
		page.note = ""
		if len(entries) > 4096 {
			page.note = "First 4096 entries · use /attach <path> for others"
			entries = entries[:4096]
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") || e.Type()&os.ModeSymlink != 0 {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if e.IsDir() || e.Type().IsRegular() && (ext == ".jpg" || ext == ".jpeg" || ext == ".png") {
				page.entries = append(page.entries, e)
			}
		}
		slices.SortFunc(page.entries, func(a, b os.DirEntry) int {
			if a.IsDir() != b.IsDir() {
				if a.IsDir() {
					return -1
				}
				return 1
			}
			return strings.Compare(a.Name(), b.Name())
		})
		if len(page.entries) == 0 {
			page.note = "No images or folders here"
		}
		return result
	}
}

func pickedImage(ws, path string) (UserImage, error) {
	root, err := os.OpenRoot(ws)
	if err != nil {
		return UserImage{}, err
	}
	defer root.Close()
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxImageBytes {
		return UserImage{}, fmt.Errorf("choose a regular image up to 12 MiB")
	}
	f, err := root.Open(path)
	if err != nil {
		return UserImage{}, err
	}
	return readImageFile(f, info, path)
}

func (m AppModel) galleryKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if k.Paste {
		return m, nil
	}
	p := m.gallery
	n := len(m.images)
	if p.dir != "" {
		n = len(p.entries)
	}
	key := keyName(k)
	// The Mac Delete key sends Backspace. It navigates only in the
	// directory browser and removes only a staged copy in the preview.
	if key == "backspace" {
		key = "delete"
		if p.dir != "" {
			key = "left"
		}
	}
	switch key {
	case "esc", "ctrl+c", "f7":
		m.gallery = nil
	case "up":
		p.pos = max(0, p.pos-1)
	case "down":
		p.pos = min(max(0, n-1), p.pos+1)
	case "left":
		if p.dir != "" && p.dir != "." {
			return m.browseImages(filepath.Dir(p.dir))
		}
		if p.dir != "" && len(m.images) > 0 {
			m.gallery = &imageGallery{}
		}
	case "delete", "f8":
		if p.dir == "" && p.pos < n {
			m.removeNumber(p.pos)
			p.pos = max(0, min(p.pos, n-2))
			if n == 1 {
				m.gallery = nil
			}
		}
	case "a":
		if p.dir == "" && n < 4 {
			return m.browseImages(".")
		}
	case "enter", "right":
		if p.dir == "" {
			m.gallery = nil
			return m, nil
		}
		if p.pos >= n {
			return m, nil
		}
		e := p.entries[p.pos]
		path := filepath.Join(p.dir, e.Name())
		if e.IsDir() {
			return m.browseImages(path)
		}
		if len(m.images) >= 4 || m.imageRead != nil || m.handingOff {
			p.note = "Wait or remove an attachment (limit 4)"
			return m, nil
		}
		target, _ := m.imageEndpoint()
		req := &imageRead{target: target}
		ws := m.projectDir()
		m.imageRead = req
		m.gallery = nil
		return m, func() tea.Msg { im, err := pickedImage(ws, path); return imageLoaded{req, im, err} }
	}
	return m, nil
}

func (m AppModel) galleryView() string {
	p := m.gallery
	var rows []string
	if p.dir != "" {
		title := " Attach  ·  " + termsafe.Line(p.dir)
		if p.note != "" {
			title += " · " + p.note
		}
		for i, e := range p.entries {
			name := termsafe.Line(e.Name())
			if e.IsDir() {
				name += "/"
			}
			if i == p.pos {
				rows = append(rows, graphHotStyle.Render("› "+name))
			} else {
				rows = append(rows, "  "+name)
			}
		}
		return m.panelRows(title, rows, p.pos, "Esc cancel|↑↓ choose|Enter open|← back")
	}
	for i, im := range m.images {
		line := fmt.Sprintf("%d  %s  ·  %d×%d  ·  %d B", i+1, im.Name, im.Width, im.Height, len(im.Data))
		if i == p.pos {
			line = graphHotStyle.Render("› " + line)
		} else {
			line = "  " + line
		}
		rows = append(rows, line)
	}
	if p.pos < len(m.images) {
		rows = append(rows, "")
		rows = append(rows, previewRows(m.images[p.pos].thumbnail, m.width, m.height-len(rows)-2)...)
	}
	return m.panelRows(" Images  ·  draft", rows, p.pos, "Esc return|Backspace/F8 remove|↑↓ preview|a add")
}
