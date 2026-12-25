//go:build darwin && !ios

package ui

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
	s "github.com/egoist/mygo/style"
)

var trayCG struct {
	cfRelease     func(uintptr)
	cfStrCreate   func(uintptr, string, uint32) uintptr
	cfDictCreate  func(uintptr, *uintptr, *uintptr, int64, uintptr, uintptr) uintptr
	cfAttrCreate  func(uintptr, uintptr, uintptr) uintptr
	cfKeyCB       uintptr
	cfValCB       uintptr
	cfBoolTrue    uintptr
	cgRGBSpace    func() uintptr
	cgSpaceRel    func(uintptr)
	cgBmpCreate   func(unsafe.Pointer, uintptr, uintptr, uintptr, uintptr, uintptr, uint32) uintptr
	cgCtxRel      func(uintptr)
	cgScaleCTM    func(uintptr, float64, float64)
	cgSetRGBFill  func(uintptr, float64, float64, float64, float64)
	cgSetTextPos  func(uintptr, float64, float64)
	cgSmooth      func(uintptr, bool)
	cgAntialias   func(uintptr, bool)
	ctUIFont      func(uint32, float64, uintptr) uintptr
	ctLineCreate  func(uintptr) uintptr
	ctLineBounds  func(uintptr, *float64, *float64, *float64) float64
	ctLineDraw    func(uintptr, uintptr)
	ctFontAttrKey uintptr
	ctCtxColorKey uintptr
	labelDict     uintptr
	valueDict     uintptr
	compactDict   uintptr
}

const (
	cfUTF8Encoding      = 0x08000100
	cgAlphaPremulLast   = 1
	ctUIFontSystem      = 2
	ctUIFontEmphasized  = 3
	trayHeightPt        = 22
	trayScale           = 2
	trayLabelFontSizePt = 8.0
	trayValueFontSizePt = 9.5
	trayPadXPt          = 2.0
	trayLabelGapPt      = 2.5
	trayColGapPt        = 6.0
)

func dlOpenFramework(name string) uintptr {
	lib, _ := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_LAZY|purego.RTLD_LOCAL)
	return lib
}

func bindSyms(lib uintptr, fns map[string]any) bool {
	if lib == 0 {
		return false
	}
	for name, fn := range fns {
		addr, err := purego.Dlsym(lib, name)
		if err != nil {
			return false
		}
		purego.RegisterFunc(fn, addr)
	}
	return true
}

var hasTrayCG = sync.OnceValue(func() bool {
	cfLib := dlOpenFramework("CoreFoundation")
	cgLib := dlOpenFramework("CoreGraphics")
	ctLib := dlOpenFramework("CoreText")
	if !bindSyms(cfLib, map[string]any{
		"CFRelease":                 &trayCG.cfRelease,
		"CFStringCreateWithCString": &trayCG.cfStrCreate,
		"CFDictionaryCreate":        &trayCG.cfDictCreate,
		"CFAttributedStringCreate":  &trayCG.cfAttrCreate,
	}) {
		return false
	}
	if !bindSyms(cgLib, map[string]any{
		"CGColorSpaceCreateDeviceRGB":   &trayCG.cgRGBSpace,
		"CGColorSpaceRelease":           &trayCG.cgSpaceRel,
		"CGBitmapContextCreate":         &trayCG.cgBmpCreate,
		"CGContextRelease":              &trayCG.cgCtxRel,
		"CGContextScaleCTM":             &trayCG.cgScaleCTM,
		"CGContextSetRGBFillColor":      &trayCG.cgSetRGBFill,
		"CGContextSetTextPosition":      &trayCG.cgSetTextPos,
		"CGContextSetShouldSmoothFonts": &trayCG.cgSmooth,
		"CGContextSetShouldAntialias":   &trayCG.cgAntialias,
	}) {
		return false
	}
	if !bindSyms(ctLib, map[string]any{
		"CTFontCreateUIFontForLanguage":    &trayCG.ctUIFont,
		"CTLineCreateWithAttributedString": &trayCG.ctLineCreate,
		"CTLineGetTypographicBounds":       &trayCG.ctLineBounds,
		"CTLineDraw":                       &trayCG.ctLineDraw,
	}) {
		return false
	}

	var err error
	if trayCG.cfKeyCB, err = purego.Dlsym(cfLib, "kCFTypeDictionaryKeyCallBacks"); err != nil {
		return false
	}
	if trayCG.cfValCB, err = purego.Dlsym(cfLib, "kCFTypeDictionaryValueCallBacks"); err != nil {
		return false
	}
	// These symbols export pointers, unlike the inline callback structs above.
	var lookup func(uintptr, string) *uintptr
	if !bindSyms(purego.RTLD_DEFAULT, map[string]any{"dlsym": &lookup}) {
		return false
	}
	boolTrue := lookup(cfLib, "kCFBooleanTrue")
	fontKey := lookup(ctLib, "kCTFontAttributeName")
	colorKey := lookup(ctLib, "kCTForegroundColorFromContextAttributeName")
	if boolTrue == nil || fontKey == nil || colorKey == nil {
		return false
	}
	trayCG.cfBoolTrue, trayCG.ctFontAttrKey, trayCG.ctCtxColorKey = *boolTrue, *fontKey, *colorKey

	makeDict := func(uiType uint32, size float64) uintptr {
		font := trayCG.ctUIFont(uiType, size, 0)
		if font == 0 {
			return 0
		}
		defer trayCG.cfRelease(font)
		keys := [2]uintptr{trayCG.ctFontAttrKey, trayCG.ctCtxColorKey}
		vals := [2]uintptr{font, trayCG.cfBoolTrue}
		return trayCG.cfDictCreate(0, &keys[0], &vals[0], 2, trayCG.cfKeyCB, trayCG.cfValCB)
	}
	trayCG.labelDict = makeDict(ctUIFontSystem, trayLabelFontSizePt)
	trayCG.valueDict = makeDict(ctUIFontEmphasized, trayValueFontSizePt)
	trayCG.compactDict = makeDict(ctUIFontSystem, 13)
	return trayCG.labelDict != 0 && trayCG.valueDict != 0 && trayCG.compactDict != 0
})

type measuredLine struct {
	line  uintptr
	width float64
}

func makeCTLine(s string, dict uintptr) measuredLine {
	if s == "" {
		return measuredLine{}
	}
	cs := trayCG.cfStrCreate(0, s, cfUTF8Encoding)
	if cs == 0 {
		return measuredLine{}
	}
	defer trayCG.cfRelease(cs)
	as := trayCG.cfAttrCreate(0, cs, dict)
	if as == 0 {
		return measuredLine{}
	}
	defer trayCG.cfRelease(as)
	line := trayCG.ctLineCreate(as)
	if line == 0 {
		return measuredLine{}
	}
	w := trayCG.ctLineBounds(line, nil, nil, nil)
	return measuredLine{line: line, width: w}
}

func measureWidth(s string, dict uintptr) float64 {
	m := makeCTLine(s, dict)
	if m.line != 0 {
		trayCG.cfRelease(m.line)
	}
	return m.width
}

var (
	compactPctW = sync.OnceValue(func() float64 { return measureWidth("88%", trayCG.valueDict) })
	minPctValW  = sync.OnceValue(func() float64 { return measureWidth("888%", trayCG.valueDict) })
	minRateValW = sync.OnceValue(func() float64 { return measureWidth("8888M", trayCG.valueDict) })
)

// Keep at most one PNG workspace between menu updates. Concurrent encodes
// always have separate workspaces and callers own their output bytes.
type trayBufferPool struct {
	spare atomic.Pointer[png.EncoderBuffer]
}

func (p *trayBufferPool) Get() *png.EncoderBuffer  { return p.spare.Swap(nil) }
func (p *trayBufferPool) Put(b *png.EncoderBuffer) { p.spare.Store(b) }

var trayBuffers trayBufferPool

// RenderTray draws a Retina @2x PNG for the current menu bar appearance.
func RenderTray(cols []TrayColumn, style string, dark bool) ([]byte, int, int, bool) {
	if len(cols) == 0 || !hasTrayCG() {
		return nil, 0, 0, false
	}

	type colLayout struct {
		topLbl, topVal  measuredLine
		botLbl, botVal  measuredLine
		hasBot          bool
		width, valRight float64
	}

	layouts := make([]colLayout, len(cols))
	defer func() {
		for _, l := range layouts {
			for _, m := range []measuredLine{l.topLbl, l.topVal, l.botLbl, l.botVal} {
				if m.line != 0 {
					trayCG.cfRelease(m.line)
				}
			}
		}
	}()

	labelDict, valueDict := trayCG.labelDict, trayCG.valueDict
	compact := style == TrayStyleCompact
	if compact {
		labelDict, valueDict = trayCG.compactDict, trayCG.compactDict
	}
	totalW := trayPadXPt * 2
	for i, col := range cols {
		var l colLayout
		l.topLbl = makeCTLine(col.Top.Label, labelDict)
		l.topVal = makeCTLine(col.Top.Value, valueDict)
		if col.Bot.Value != "" {
			l.hasBot = true
			l.botLbl = makeCTLine(col.Bot.Label, labelDict)
			l.botVal = makeCTLine(col.Bot.Value, valueDict)
		}
		labelW := max(l.topLbl.width, l.botLbl.width)
		valueW := max(l.topVal.width, l.botVal.width)
		if compact {
			l.width = valueW
			if labelW > 0 {
				l.width += labelW + 4
			}
			l.valRight = l.width
		} else if labelW == 0 {
			// Center both rows as a group, keeping the percent signs aligned.
			l.width = max(valueW, compactPctW())
			l.valRight = (l.width + valueW) / 2
		} else {
			minWidth := minPctValW
			if col.Top.Label == "↑" || col.Top.Label == "R" {
				minWidth = minRateValW
			}
			l.width = labelW + trayLabelGapPt + max(valueW, minWidth())
			l.valRight = l.width
		}
		layouts[i] = l
		if i > 0 {
			totalW += trayColGapPt
		}
		totalW += l.width
	}

	widthPt := int(math.Ceil(totalW))
	if widthPt < 16 {
		widthPt = 16
	}
	pxW := widthPt * trayScale
	pxH := trayHeightPt * trayScale
	buf := make([]byte, pxW*pxH*4)

	space := trayCG.cgRGBSpace()
	if space == 0 {
		return nil, 0, 0, false
	}
	defer trayCG.cgSpaceRel(space)

	// Core Graphics retains the pixel buffer until CGContextRelease.
	var pixels runtime.Pinner
	pixels.Pin(&buf[0])
	defer pixels.Unpin()
	ctx := trayCG.cgBmpCreate(unsafe.Pointer(&buf[0]), uintptr(pxW), uintptr(pxH), 8, uintptr(pxW*4), space, cgAlphaPremulLast)
	if ctx == 0 {
		return nil, 0, 0, false
	}
	defer trayCG.cgCtxRel(ctx)

	trayCG.cgAntialias(ctx, true)
	trayCG.cgSmooth(ctx, false)
	trayCG.cgScaleCTM(ctx, trayScale, trayScale)

	ink := s.RGB(0, 0, 0)
	if dark {
		ink = s.RGB(255, 255, 255)
	}
	drawLine := func(m measuredLine, x, y, alpha float64, color s.Color) {
		if m.line == 0 {
			return
		}
		if light, night, ok := color.Pair(); ok {
			color = light
			if dark {
				color = night
			}
		} else if !color.IsSet() {
			color = ink
		}
		trayCG.cgSetRGBFill(ctx, float64(color.R)/255, float64(color.G)/255, float64(color.B)/255, alpha)
		trayCG.cgSetTextPos(ctx, x, y)
		trayCG.ctLineDraw(m.line, ctx)
	}

	x := trayPadXPt + (float64(widthPt)-totalW)/2
	for i, l := range layouts {
		valRight := x + l.valRight
		col := cols[i]
		if l.hasBot {
			drawLine(l.topLbl, x, 12.5, 0.87, ink)
			drawLine(l.topVal, valRight-l.topVal.width, 12.0, 1.0, col.Top.color)
			drawLine(l.botLbl, x, 2.5, 0.87, ink)
			drawLine(l.botVal, valRight-l.botVal.width, 2.0, 1.0, col.Bot.color)
		} else if compact {
			drawLine(l.topLbl, x, 6.5, 1, ink)
			drawLine(l.topVal, valRight-l.topVal.width, 6.5, 1, col.Top.color)
		} else {
			drawLine(l.topLbl, x, 8.0, 0.87, ink)
			drawLine(l.topVal, valRight-l.topVal.width, 7.4, 1.0, col.Top.color)
		}
		x += l.width + trayColGapPt
	}

	// Core Graphics premultiplies the color channels by alpha.
	img := &image.RGBA{
		Pix:    buf,
		Stride: pxW * 4,
		Rect:   image.Rect(0, 0, pxW, pxH),
	}

	var out bytes.Buffer
	// This tiny image goes directly to AppKit. Deflating each refresh
	// allocates more than the entire uncompressed menu bar bitmap.
	encoder := png.Encoder{CompressionLevel: png.NoCompression, BufferPool: &trayBuffers}
	if err := encoder.Encode(&out, img); err != nil {
		return nil, 0, 0, false
	}
	return out.Bytes(), widthPt, trayHeightPt, true
}
