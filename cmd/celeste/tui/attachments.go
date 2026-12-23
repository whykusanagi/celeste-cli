package tui

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/imagefit"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"
)

// UserImage is only carried by a live TurnRequest. Sessions and exports
// retain a text receipt and no path or recoverable image bytes.
type UserImage struct {
	Name, Format  string
	Width, Height int
	thumbnail     *image.RGBA
	Data          []byte `json:"-"`
}

func (im UserImage) MediaType() string { return "image/" + im.Format }
func (im UserImage) Base64() string    { return base64.StdEncoding.EncodeToString(im.Data) }
func (im UserImage) DataURL() string   { return "data:" + im.MediaType() + ";base64," + im.Base64() }
func (im UserImage) String() string    { return fmt.Sprintf("[image %dx%d]", im.Width, im.Height) }

const maxStageBytes = 8 << 20

const maxImageBytes = 12 << 20

type imageRead struct {
	target string
	paste  *clipboardRequest
	cancel context.CancelFunc
}

func (m *AppModel) cancelImageRead() {
	if m.imageRead != nil && m.imageRead.paste != nil && m.input.clipboard == m.imageRead.paste {
		m.input.clipboard = nil
	}
	if m.imageRead != nil && m.imageRead.cancel != nil {
		m.imageRead.cancel()
	}
	m.imageRead = nil
}

type imageLoaded struct {
	request *imageRead
	image   UserImage
	err     error
}

func loadUserImage(path string) (UserImage, error) {
	var result UserImage
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() {
		return result, fmt.Errorf("choose a regular PNG or JPEG file")
	}
	if before.Size() > maxImageBytes {
		return result, fmt.Errorf("image exceeds 12 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return result, err
	}
	return readImageFile(f, before, path)
}

func readImageFile(f *os.File, before os.FileInfo, path string) (UserImage, error) {
	var result UserImage

	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) {
		return result, fmt.Errorf("attachment changed while opening")
	}
	raw, err := io.ReadAll(io.LimitReader(f, (maxImageBytes)+1))
	if err != nil || len(raw) > maxImageBytes {
		return result, fmt.Errorf("cannot read image within 12 MiB")
	}
	return decodeUserImage(filepath.Base(path), raw)
}

func decodeUserImage(name string, raw []byte) (UserImage, error) {
	var result UserImage
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "png" && format != "jpeg") {
		return result, fmt.Errorf("only PNG and JPEG images are supported")
	}
	if cfg.Height <= 0 || cfg.Width <= 0 || cfg.Width > 12000000/cfg.Height {
		return result, fmt.Errorf("image exceeds 12 megapixels")
	}
	fit, err := imagefit.Fit(raw, format, imagefit.Universal.WithMaxDim(2000))
	if err != nil {
		return result, err
	}
	// Fit can pass through small inputs after reading only the header.
	decoded, _, err := image.Decode(bytes.NewReader(fit.Data))
	if err != nil {
		return result, fmt.Errorf("incomplete or damaged image")
	}
	return UserImage{thumbnail: makeThumbnail(decoded), Name: termsafe.Line(name), Format: fit.Format, Width: fit.Width, Height: fit.Height, Data: fit.Data}, nil
}

func (m AppModel) imageEndpoint() (string, bool) {
	client, ok := m.llmClient.(ActiveEndpointer)
	if !ok {
		return "", false
	}
	ep := client.ActiveEndpoint()
	target := endpointID(ep) + "\x00" + ep.Model
	entry, _ := providers.ReportedModel(ep.Provider, ep.BaseURL, ep.APIKey, ep.Model)
	supported, _ := providers.ResolveImageInput(ep.Provider, ep.BaseURL, ep.Model, entry.ImageInput, ep.ImageInput)
	return target, supported != nil && *supported
}

func (m *AppModel) clearImageDraft() {
	m.cancelImageRead()
	m.images = nil
	m.imageTarget = ""
}

// Handle explicit composer actions before input history, slash-command
// dispatch or turn queues. Enter during a raw paste is still a separator.
func (m AppModel) imageKey(k tea.KeyMsg) (AppModel, tea.Cmd, bool) {
	if !k.Alt && k.Paste && k.Type == tea.KeyRunes && len(k.Runes) <= 32768 && m.acceptsImagePaste() {
		if path := pastedImagePath(string(k.Runes)); path != "" {
			return m.stageImageFile(path, false)
		}
	}
	if k.Alt || k.Paste || m.input.capture {
		return m, nil, false
	}
	if k.Type == tea.KeyCtrlV && m.acceptsImagePaste() {
		return m.beginClipboardPaste()
	}
	if k.Type == tea.KeyF7 && m.canShowPanel() {
		if m.imageRead != nil || m.handingOff {
			m.status = m.status.SetText("Wait for loading to finish")
			return m, nil, true
		}
		m.gallery = &imageGallery{pos: max(0, len(m.images)-1)}
		if len(m.images) == 0 {
			next, cmd := m.browseImages(".")
			return next, cmd, true
		}
		return m, nil, true
	}
	if (k.Type == tea.KeyEsc || k.Type == tea.KeyF8) && (len(m.images) > 0 || m.imageRead != nil) {
		m.removeImage()
		return m, nil, true
	}
	if k.Type != tea.KeyEnter && k.Type != tea.KeyTab {
		return m, nil, false
	}
	if m.input.rawSeparator(k, m.input.lastKeyAt, keyClock()) || m.input.tailArmed || !m.input.overflowAt.IsZero() && keyClock().Sub(m.input.overflowAt) < pasteRestoreGap {
		return m, nil, false
	}
	if m.imageRead != nil && m.imageRead.paste != nil {
		m.status = m.status.SetText("Reading clipboard · Esc cancel")
		return m, nil, true
	}
	content := m.input.Value()
	cmd, arg, _ := strings.Cut(strings.TrimSpace(content), " ")
	if !m.input.multilinePaste && (cmd == "/attach" || cmd == "/detach" || cmd == "/preview") {
		if k.Type == tea.KeyTab {
			m.status = m.status.SetText("Use Enter for attachments")
			return m, nil, true
		}
		arg = strings.TrimSpace(arg)
		if cmd == "/preview" || cmd == "/detach" && arg != "" {
			i, err := strconv.Atoi(arg)
			if err != nil || i <= 0 || i > len(m.images) || m.imageRead != nil {
				m.status = m.status.SetText("Choose a staged image number · F7 review")
				return m, nil, true
			}
			if cmd == "/preview" {
				m.gallery = &imageGallery{pos: i - 1}
			} else {
				m.removeNumber(i - 1)
			}
			m.resetComposer()
			return m, nil, true
		}
		if cmd == "/detach" {
			m.removeImage()
			m.resetComposer()
			return m, nil, true
		}
		if arg == "" && m.imageRead == nil && !m.handingOff {
			m.resetComposer()
			next, read := m.browseImages(".")
			return next, read, true
		}
		clipboard := arg == "--clipboard"
		if len(arg) >= 2 && ((arg[0] == '"' && arg[len(arg)-1] == '"') || (arg[0] == '\'' && arg[len(arg)-1] == '\'')) {
			arg = arg[1 : len(arg)-1]
		}
		if arg == "" || strings.ContainsAny(arg, "\r\n") {
			m.status = m.status.SetText("Use /attach <PNG or JPEG path> or /attach --clipboard")
			return m, nil, true
		}
		if m.imageRead != nil || len(m.images) >= 4 || m.handingOff {
			m.status = m.status.SetText("Esc cancels loading or removes the last image (limit 4)")
			return m, nil, true
		}
		if clipboard {
			target, _ := m.imageEndpoint()
			req, read := clipboardAttachment(target)
			m.imageRead = req
			m.resetComposer()
			return m, func() tea.Msg { return read() }, true
		}
		if !filepath.IsAbs(arg) {
			arg = filepath.Join(m.workDir, arg)
		}
		return m.stageImageFile(arg, true)
	}
	// Unmarked pastes arrive as ordinary keystrokes. Wait for the
	// complete line and use the first Enter to stage, never to send.
	if !m.input.multilinePaste {
		if path := pastedImagePath(content); path != "" {
			if k.Type == tea.KeyTab {
				m.status = m.status.SetText("Enter attaches the image for review")
				return m, nil, true
			}
			return m.stageImageFile(path, true)
		}
	}
	if m.imageRead == nil && len(m.images) == 0 {
		if !m.input.multilinePaste || strings.TrimSpace(content) == "" {
			return m, nil, false
		}
		if m.turnActive() || m.handingOff || m.dispatchPending || k.Type == tea.KeyTab {
			m.status = m.status.SetText("Paste held · Enter when idle")
			return m, nil, true
		}
		// Dispatch the reviewed block literally, including leading slash lines
		// and outer whitespace. It must never become an app command.
		m.input, _ = m.input.Update(k)
		m.skills = m.skills.SetCurrentInput("")
		next, out := m.submitPrompt(content, nil)
		return next, out, true
	}
	if m.imageRead != nil || m.turnActive() || m.handingOff || k.Type == tea.KeyTab || m.dispatchPending {
		m.status = m.status.SetText("Image held · Esc remove · Enter when idle")
		return m, nil, true
	}
	if src, ok := m.llmClient.(ActiveEndpointer); ok && len(m.images) > 1 {
		ep := src.ActiveEndpoint()
		if info, found := providers.ReportedModel(ep.Provider, ep.BaseURL, ep.APIKey, ep.Model); found && info.MultipleImages != nil && !*info.MultipleImages {
			m.status = m.status.SetText("Model accepts one image · Esc remove last · F7 review")
			return m, nil, true
		}
	}
	target, supported := m.imageEndpoint()
	if target != m.imageTarget {
		m.status = m.status.SetText("Model or endpoint changed · Esc remove and reattach")
		return m, nil, true
	}
	if !supported {
		reason := "Image support unknown"
		if src, ok := m.llmClient.(ActiveEndpointer); ok {
			ep := src.ActiveEndpoint()
			if info, found := providers.ReportedModel(ep.Provider, ep.BaseURL, ep.APIKey, ep.Model); found && info.ImageInput != nil && !*info.ImageInput {
				reason = "Model does not accept images"
			}
		}
		m.status = m.status.SetText(reason + " · Esc removes image and keeps text")
		return m, nil, true
	}
	if !m.input.multilinePaste && strings.HasPrefix(strings.TrimSpace(content), "/") {
		m.status = m.status.SetText("Esc removes the last image · detach all before commands")
		return m, nil, true
	}
	imgs := m.images
	m.clearImageDraft()
	m.resetComposer()
	next, cmdOut := m.submitPrompt(content, imgs)
	return next, cmdOut, true
}
func (m *AppModel) resetComposer() {
	m.input = m.input.SetValue("")
	m.input.clearNotice()
	m.input.suggestions = nil
	m.input.pastedInfo = ""
	m.skills = m.skills.SetCurrentInput("")
}
func (m *AppModel) removeImage() {
	if m.imageRead != nil {
		m.cancelImageRead()
		m.status = m.status.SetText("Image load cancelled")
	} else if len(m.images) > 0 {
		m.removeNumber(len(m.images) - 1)
	} else {
		m.status = m.status.SetText("No image attached")
	}
}
func (m AppModel) loadedImage(msg imageLoaded) AppModel {
	if msg.request == nil || m.imageRead != msg.request {
		return m
	}
	m.imageRead = nil
	if msg.err != nil {
		m.status = m.status.SetText("Attachment failed · " + termsafe.Line(msg.err.Error()))
		return m
	}
	total := len(msg.image.Data)
	for _, im := range m.images {
		total += len(im.Data)
	}
	if total > maxStageBytes {
		m.status = m.status.SetText("Images exceed the combined 8 MiB limit")
		return m
	}
	if len(m.images) > 0 && m.imageTarget != msg.request.target {
		m.status = m.status.SetText("Model changed · Esc removes the last image")
		return m
	}
	m.imageTarget = msg.request.target
	m.images = append(m.images, msg.image)
	m.status = m.status.SetText("Image staged · Enter send · Esc remove")
	return m
}
func (m AppModel) imageRow() string {
	if m.imageRead != nil {
		if m.imageRead.paste != nil {
			return graphHotStyle.Render(" Esc cancel · Reading clipboard…")
		}
		return graphHotStyle.Render(" Esc cancel · Loading image…")
	}
	if len(m.images) == 0 {
		return ""
	}
	im := m.images[len(m.images)-1]
	tail := "Esc remove"
	if m.width >= 56 {
		tail += " · F7 review · F8 remove"
	}
	if target, ok := m.imageEndpoint(); !ok || target != m.imageTarget {
		tail = "Held · " + tail
	}
	// graphPair drops the right side when space runs out. Keep the exit.
	if m.width < 24 {
		return graphKeyStyle.Render("Esc remove · " + im.Name)
	}
	return graphPair(graphHotStyle.Render(fmt.Sprintf(" ◈ %d  ", len(m.images)))+graphValueStyle.Render(im.Name)+graphFilterStyle.Render(fmt.Sprintf("  %d×%d · %d B", im.Width, im.Height, len(im.Data))), graphKeyStyle.Render(tail+" "), m.width)
}
