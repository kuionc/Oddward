// SPDX-License-Identifier: GPL-3.0-or-later

package launcher

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

const (
	updateImgIdle uint8 = iota
	updateImgLoading
	updateImgReady
	updateImgFailed
)

type updateImageSlot struct {
	mu      sync.Mutex
	bmp     *ui.Bitmap
	status  uint8
	started bool
	sig     *ui.Signal[*ui.Bitmap]
	statSig *ui.Signal[uint8]
}

// updateNotesMedia caches decoded release-note illustrations per URL on the
// Shell so reopening or scrolling the changelog never re-downloads images.
type updateNotesMedia struct {
	mu    sync.Mutex
	slots map[string]*updateImageSlot
}

func (m *updateNotesMedia) ensureLocked() {
	if m.slots == nil {
		m.slots = make(map[string]*updateImageSlot)
	}
}

func (m *updateNotesMedia) slotWithStatus(url string, initial uint8) *updateImageSlot {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	if sl, ok := m.slots[url]; ok {
		return sl
	}
	sl := &updateImageSlot{
		status:  initial,
		sig:     ui.NewSignal[*ui.Bitmap](nil),
		statSig: ui.NewSignal[uint8](initial),
	}
	m.slots[url] = sl
	return sl
}

func (m *updateNotesMedia) slot(url string) *updateImageSlot {
	return m.slotWithStatus(url, updateImgIdle)
}

func (m *updateNotesMedia) dispose() {
	m.mu.Lock()
	slots := m.slots
	m.slots = nil
	m.mu.Unlock()
	for _, sl := range slots {
		sl.mu.Lock()
		bmp := sl.bmp
		sl.bmp = nil
		sl.mu.Unlock()
		if bmp != nil {
			bmp.ReleasePixels()
		}
	}
}

// SetUpdateNotesImage pre-populates a release-note illustration for tests and
// deterministic preview frames without performing network I/O.
func (s *Shell) SetUpdateNotesImage(rawURL string, bmp *ui.Bitmap) {
	if rawURL == "" || bmp == nil {
		return
	}
	sl := s.updateNotesMedia.slot(rawURL)
	sl.mu.Lock()
	sl.bmp = bmp
	sl.status = updateImgReady
	sl.started = true
	sl.mu.Unlock()
	sl.sig.Set(bmp)
	sl.statSig.Set(updateImgReady)
}

func (s *Shell) loadUpdateNotesImageSlot(c *ui.Context, rawURL string) *updateImageSlot {
	backend := s.UpdateNotesBackend
	initial := updateImgLoading
	if backend == nil {
		initial = updateImgFailed
	}
	sl := s.updateNotesMedia.slotWithStatus(rawURL, initial)
	sl.mu.Lock()
	if sl.started {
		sl.mu.Unlock()
		return sl
	}
	sl.started = true
	if backend == nil {
		sl.status = updateImgFailed
		sl.mu.Unlock()
		return sl
	}
	sl.status = updateImgLoading
	sl.mu.Unlock()

	ctx := s.ctx
	go func() {
		fetchCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		data, err := backend.FetchImage(fetchCtx, rawURL)
		cancel()
		var bmp *ui.Bitmap
		if err == nil && len(data) > 0 {
			if img := decodeImageRGBA(data); img != nil {
				bmp = ui.NewBitmap(img)
			}
		}
		if ctx.Err() != nil {
			if bmp != nil {
				bmp.ReleasePixels()
			}
			return
		}
		c.Post(func() {
			if s.ctx.Err() != nil {
				if bmp != nil {
					bmp.ReleasePixels()
				}
				return
			}
			sl.mu.Lock()
			if sl.status == updateImgReady && sl.bmp != nil {
				sl.mu.Unlock()
				if bmp != nil {
					bmp.ReleasePixels()
				}
				return
			}
			if bmp != nil {
				sl.bmp = bmp
				sl.status = updateImgReady
				sl.mu.Unlock()
				sl.sig.Set(bmp)
				sl.statSig.Set(updateImgReady)
			} else {
				sl.status = updateImgFailed
				sl.mu.Unlock()
				sl.statSig.Set(updateImgFailed)
			}
		})
	}()
	return sl
}

func (s *Shell) updateMarkdownOptions(c *ui.Context, coverMaxH float32) *markdown.Options {
	tone := s.tone()
	toneText := s.toneText()
	bodyText := style.Hex("#CBD3DF")
	subHeading := style.Hex("#EEF2F8")
	inlineCode := style.Hex("#E4E9F2")
	th := &markdown.Theme{
		FontSize:            13.5,
		LineHeight:          1.76,
		CodeFont:            monoFont,
		CodeLineHeight:      1.45,
		Text:                bodyText,
		Muted:               muted,
		Link:                toneText,
		Strong:              style.Hex("#F3F6FB"),
		StrongWeight:        600,
		LinkWeight:          500,
		Code:                inlineCode,
		CodeBackground:      style.RGBA(255, 255, 255, .08),
		CodeSize:            0.88,
		InlineCodeSize:      0.90,
		BlockSpacing:        0.88,
		ItemSpacing:         0.40,
		ListIndent:          1.50,
		QuoteBar:            tone.Alpha(.85),
		QuoteBarWidth:       3,
		QuoteText:           bodyText.Alpha(.88),
		Rule:                style.RGBA(255, 255, 255, .08),
		CodeBlockBackground: style.RGBA(8, 10, 16, .62),
		CodeBlockBorder:     style.RGBA(255, 255, 255, .08),
		CodeBlockRadius:     10,
		CodeBlockPadding:    0.85,
		TableBorder:         style.RGBA(255, 255, 255, .10),
		TableHeader:         style.RGBA(255, 255, 255, .05),
		TableStripe:         style.RGBA(255, 255, 255, .02),
		Headings: [6]markdown.HeadingStyle{
			{Size: 1.32, Weight: 700, Color: pureWhite, Top: 0.04, Bottom: 0.56, Rule: false},
			{Size: 1.14, Weight: 700, Color: pureWhite, Top: 1.10, Bottom: 0.44, Rule: true},
			{Size: 1.03, Weight: 600, Color: subHeading, Top: 0.85, Bottom: 0.30},
			{Size: 0.98, Weight: 600, Color: subHeading, Top: 0.72, Bottom: 0.26},
			{Size: 0.94, Weight: 600, Color: bodyText, Top: 0.60, Bottom: 0.24},
			{Size: 0.90, Weight: 600, Color: muted, Top: 0.55, Bottom: 0.24},
		},
	}

	return &markdown.Options{
		Theme:              th,
		PreserveLineBreaks: false,
		WrapCode:           true,
		OnLink: func(dest string) {
			if s.OpenURL == nil {
				return
			}
			trimmed := strings.TrimSpace(dest)
			low := strings.ToLower(trimmed)
			if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") {
				s.OpenURL(trimmed)
			}
		},
		LoadImage: func(rawURL string) (ui.ImageSource, error) {
			sl := s.updateNotesMedia.slot(rawURL)
			sl.mu.Lock()
			if sl.status == updateImgReady && sl.bmp != nil {
				bmp := sl.bmp
				sl.mu.Unlock()
				return bmp, nil
			}
			sl.mu.Unlock()
			if s.UpdateNotesBackend == nil {
				return nil, context.Canceled
			}
			fetchCtx, cancel := context.WithTimeout(s.ctx, 20*time.Second)
			defer cancel()
			data, err := s.UpdateNotesBackend.FetchImage(fetchCtx, rawURL)
			if err != nil {
				return nil, err
			}
			img := decodeImageRGBA(data)
			if img == nil {
				return nil, context.Canceled
			}
			bmp := ui.NewBitmap(img)
			s.SetUpdateNotesImage(rawURL, bmp)
			return bmp, nil
		},
		Block: func(d *parser.Document, i int) bool {
			return s.renderUpdateMarkdownImageBlock(c, d, i, coverMaxH)
		},
	}
}

type mdImageItem struct {
	dest, alt, title string
}

type releaseHeroCover struct {
	ImageURL        string
	Alt             string
	Title           string
	CreditPrefix    string
	CreditLinkLabel string
	CreditLinkURL   string
	CreditPlain     string
}

func extractReleaseHeroCover(md string) (releaseHeroCover, string) {
	if strings.TrimSpace(md) == "" {
		return releaseHeroCover{}, md
	}
	d := parser.Parse(md)
	var topBlocks []int
	for i := range d.Children(0) {
		topBlocks = append(topBlocks, i)
		if len(topBlocks) >= 3 {
			break
		}
	}
	imgPos := -1
	var item mdImageItem
	for idx, bi := range topBlocks {
		b := d.Block(bi)
		if b == nil {
			continue
		}
		if idx == 0 && b.Kind == parser.Heading && b.Level <= 2 {
			continue
		}
		if items, ok := extractImageOnlyParagraph(d, bi); ok && len(items) == 1 && items[0].dest != "" {
			imgPos = idx
			item = items[0]
		}
		break
	}
	if imgPos < 0 {
		return releaseHeroCover{}, md
	}

	imgBlock := d.Block(topBlocks[imgPos])
	cutStart, cutEnd := imgBlock.Start, imgBlock.End
	hero := releaseHeroCover{
		ImageURL: item.dest,
		Alt:      item.alt,
		Title:    item.title,
	}

	if imgPos+1 < len(topBlocks) {
		ci := topBlocks[imgPos+1]
		if cb := d.Block(ci); cb != nil && cb.Kind == parser.Paragraph {
			in := d.Inlines(ci)
			plain := strings.TrimSpace(parser.PlainText(in))
			if isReleaseCoverCredit(plain) {
				hero.CreditPlain = strings.TrimRight(plain, "。. ")
				linkLabel, linkURL := firstMarkdownLink(in)
				if linkLabel != "" && linkURL != "" {
					hero.CreditLinkLabel = linkLabel
					hero.CreditLinkURL = linkURL
					if idx := strings.Index(hero.CreditPlain, linkLabel); idx >= 0 {
						prefix := strings.TrimSpace(hero.CreditPlain[:idx])
						prefix = strings.TrimRight(prefix, "：: ·")
						hero.CreditPrefix = prefix
					}
				}
				cutEnd = cb.End
			}
		}
	}

	if cutStart < 0 || cutEnd > len(md) || cutStart >= cutEnd {
		return hero, md
	}
	before := strings.TrimRight(md[:cutStart], " \t\r\n")
	after := strings.TrimLeft(md[cutEnd:], " \t\r\n")
	if before == "" {
		return hero, after
	}
	if after == "" {
		return hero, before
	}
	return hero, before + "\n\n" + after
}

func isReleaseCoverCredit(plain string) bool {
	if plain == "" || len(plain) > 140 {
		return false
	}
	low := strings.ToLower(plain)
	for _, cue := range []string{"头图", "插画", "画师", "封面", "illustration", "artwork", "cover", "credit", "@"} {
		if strings.Contains(low, cue) {
			return true
		}
	}
	return false
}

func firstMarkdownLink(in []parser.Inline) (label, dest string) {
	for k := 0; k < len(in); k++ {
		if in[k].Kind == parser.Link {
			d := strings.TrimSpace(in[k].Dest)
			low := strings.ToLower(d)
			if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://") {
				lbl := strings.TrimSpace(parser.PlainText(in[k+1 : in[k].Next]))
				if lbl != "" {
					return lbl, d
				}
			}
		}
	}
	return "", ""
}

func (s *Shell) renderHeroPoster(c *ui.Context, hero releaseHeroCover, maxW, maxH float32) {
	slot := s.loadUpdateNotesImageSlot(c, hero.ImageURL)
	label := hero.Alt
	if label == "" {
		label = Localize("版本封面插画")
	}
	ui.Column().Key("update-hero-poster").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
		ui.Show(func() bool {
			return slot.sig.Get() != nil
		}, func() {
			ui.Row().Style(
				style.MaxWidth(maxW),
				style.Radius(12),
				style.Overflow(style.Clip),
				style.BorderWidth(1),
				style.BorderColor(style.RGBA(255, 255, 255, .10)),
				style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 32, Spread: -6, Color: style.RGBA(0, 0, 0, .50)}),
			).Children(func() {
				img := ui.Image(func() ui.ImageSource { return slot.sig.Get() }).Fit(ui.Contain).Label(label)
				img.Style(
					style.MaxWidth(maxW),
					style.MaxHeight(maxH),
					style.Dynamic(func() style.Attr {
						bmp := slot.sig.Get()
						if bmp == nil {
							return style.Attr{}
						}
						iw, ih := bmp.Size()
						if iw <= 0 || ih <= 0 {
							return style.Attr{}
						}
						fw, fh := float32(iw), float32(ih)
						scale := min(maxW/fw, maxH/fh)
						if scale > 1 {
							scale = 1
						}
						return style.Of(
							style.Width(fw*scale),
							style.Height(fh*scale),
						)
					}),
				)
				if hero.Title != "" {
					img.Tooltip(hero.Title)
				}
			})
		}, func() {
			ui.Column().Role(ui.RoleImage).Label(label).Style(
				style.Width(maxW), style.Height(min(maxH, 168)), style.Radius(12),
				style.Justify(style.Center), style.Align(style.Center), style.Gap(8),
				style.Background(style.RGBA(255, 255, 255, .035)),
				style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, .08)),
			).Children(func() {
				ui.Box().Style(style.TextColor(muted)).Children(func() { glyph("\uE91B", 20) })
				ui.Text(func() string {
					if slot.statSig.Get() == updateImgLoading {
						return Localize("正在加载封面…")
					}
					return label
				}).Style(style.FontSize(11.5), style.TextColor(muted), style.SingleLine(true))
			})
		})

		if hero.CreditLinkLabel != "" && hero.CreditLinkURL != "" {
			ui.Row().Style(style.Align(style.Center), style.Justify(style.Center), style.Gap(4)).Children(func() {
				if hero.CreditPrefix != "" {
					ui.Text(hero.CreditPrefix).Style(style.FontSize(11.5), style.TextColor(muted))
				}
				if s.OpenURL != nil {
					linkURL := hero.CreditLinkURL
					b := ui.ButtonBase().Key("update-cover-credit").Label(Localize("插画作者 ")+hero.CreditLinkLabel).Style(
						style.Padding(0), style.Gap(3), style.Align(style.Center),
						style.Background(style.Transparent), style.TextColor(s.toneText()),
						style.Hover(style.TextColor(paper)),
					)
					b.Children(func() {
						ui.Text(hero.CreditLinkLabel).Style(style.FontSize(11.5), style.FontWeight(500), style.SingleLine(true))
					}).OnClick(func() { s.OpenURL(linkURL) })
				} else {
					ui.Text(hero.CreditLinkLabel).Style(style.FontSize(11.5), style.TextColor(muted))
				}
			})
		} else if hero.CreditPlain != "" {
			ui.Text(hero.CreditPlain).Style(style.FontSize(11.5), style.TextColor(muted), style.SingleLine(true))
		}
	})
}

func extractImageOnlyParagraph(d *parser.Document, i int) ([]mdImageItem, bool) {
	b := d.Block(i)
	if b == nil || b.Kind != parser.Paragraph {
		return nil, false
	}
	in := d.Inlines(i)
	if len(in) == 0 {
		return nil, false
	}
	var out []mdImageItem
	for k := 0; k < len(in); k = in[k].Next {
		n := &in[k]
		switch n.Kind {
		case parser.Image:
			alt := strings.TrimSpace(parser.PlainText(in[k+1 : n.Next]))
			out = append(out, mdImageItem{dest: strings.TrimSpace(n.Dest), alt: alt, title: n.Title})
		case parser.SoftBreak, parser.LineBreak:
		case parser.Text:
			if strings.TrimSpace(n.Text) != "" {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	return out, len(out) > 0
}

// renderUpdateMarkdownImageBlock intercepts image-only paragraphs (such as
// release cover artwork) and renders them cleanly aligned with the document
// flow, rounded and height-bounded without clunky dark matte frames.
func (s *Shell) renderUpdateMarkdownImageBlock(c *ui.Context, d *parser.Document, i int, maxH float32) bool {
	items, ok := extractImageOnlyParagraph(d, i)
	if !ok {
		return false
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(10), style.Align(style.Center)).Children(func() {
		for _, item := range items {
			item := item
			slot := s.loadUpdateNotesImageSlot(c, item.dest)
			label := item.alt
			if label == "" {
				label = Localize("版本插画")
			}
			ui.Show(func() bool {
				return slot.sig.Get() != nil
			}, func() {
				ui.Row().Style(
					style.Width(style.Fill),
					style.Justify(style.Center),
					style.Align(style.Center),
					style.Padding(12),
					style.Radius(12),
					style.Dynamic(func() style.Attr {
						prefs := c.Preferences()
						if prefs.HighContrast || prefs.ReduceTransparency {
							return style.Background(s.theme.SurfaceHover)
						}
						return style.Background(style.RGBA(255, 255, 255, .028))
					}),
				).Children(func() {
					ui.Row().Style(
						style.MaxWidth(style.Percent(100)),
						style.Radius(8),
						style.Overflow(style.Clip),
						style.Shadow(style.BoxShadow{X: 0, Y: 10, Blur: 26, Spread: -4, Color: style.RGBA(0, 0, 0, .42)}),
					).Children(func() {
						img := ui.Image(func() ui.ImageSource { return slot.sig.Get() }).Fit(ui.Contain).Label(label)
						img.Style(
							style.MaxWidth(style.Percent(100)),
							style.MaxHeight(maxH),
							style.Dynamic(func() style.Attr {
								bmp := slot.sig.Get()
								if bmp == nil {
									return style.Attr{}
								}
								iw, ih := bmp.Size()
								if iw <= 0 || ih <= 0 {
									return style.Attr{}
								}
								fw, fh := float32(iw), float32(ih)
								ratio := fw / fh
								dispW := fw
								if fh > maxH {
									dispW = fw * (maxH / fh)
								}
								return style.Of(
									style.Width(dispW),
									style.Height(style.Auto),
									style.AspectRatio(ratio),
								)
							}),
						)
						if item.title != "" {
							img.Tooltip(item.title)
						}
					})
				})
			}, func() {
				ui.Row().Role(ui.RoleImage).Label(label).Style(
					style.Width(style.Fill),
					style.Padding(12, 16),
					style.Radius(10),
					style.Align(style.Center),
					style.Gap(10),
					style.Background(style.RGBA(255, 255, 255, .04)),
					style.BorderWidth(1),
					style.BorderColor(style.RGBA(255, 255, 255, .08)),
				).Children(func() {
					ui.Box().Style(style.TextColor(muted)).Children(func() { glyph("\uE91B", 15) })
					ui.Text(func() string {
						if slot.statSig.Get() == updateImgLoading {
							return Localize("正在加载插画 · ") + label
						}
						return label
					}).Style(style.FontSize(12), style.TextColor(muted), style.SingleLine(true))
				})
			})
		}
	})
	return true
}
