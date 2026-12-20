package tray

import (
	"encoding/binary"
	"errors"
	"strings"
	"sync"
)

const (
	defaultTooltip   = "switchacc"
	defaultOpenLabel = "Open switchacc"
	defaultExitLabel = "Exit"
)

var (
	ErrUnavailable = errors.New("system tray is unavailable on this host")
	errInvalidICO  = errors.New("invalid ICO payload")
)

type Labels struct {
	Tooltip   string
	OpenLabel string
	ExitLabel string
}

type Config struct {
	Tooltip   string
	OpenLabel string
	ExitLabel string
	IconICO   []byte
	IconPNG   []byte
	OnRestore func()
	OnExit    func()
}

type Controller interface {
	Show() error
	Hide()
	SetLabels(labels Labels)
	Visible() bool
	Close()
}

var platformControllerFactory func(Config) Controller

func New(cfg Config) Controller {
	normalized := normalizeConfig(cfg)
	if platformControllerFactory != nil {
		if ctrl := platformControllerFactory(normalized); ctrl != nil {
			return ctrl
		}
	}
	return &unavailableTrayController{
		labels: normalizeLabels(Labels{
			Tooltip:   normalized.Tooltip,
			OpenLabel: normalized.OpenLabel,
			ExitLabel: normalized.ExitLabel,
		}),
	}
}

func normalizeLabels(in Labels) Labels {
	out := Labels{
		Tooltip:   strings.TrimSpace(in.Tooltip),
		OpenLabel: strings.TrimSpace(in.OpenLabel),
		ExitLabel: strings.TrimSpace(in.ExitLabel),
	}
	if out.Tooltip == "" {
		out.Tooltip = defaultTooltip
	}
	if out.OpenLabel == "" {
		out.OpenLabel = defaultOpenLabel
	}
	if out.ExitLabel == "" {
		out.ExitLabel = defaultExitLabel
	}
	return out
}

func normalizeConfig(cfg Config) Config {
	labels := normalizeLabels(Labels{
		Tooltip:   cfg.Tooltip,
		OpenLabel: cfg.OpenLabel,
		ExitLabel: cfg.ExitLabel,
	})
	cfg.Tooltip = labels.Tooltip
	cfg.OpenLabel = labels.OpenLabel
	cfg.ExitLabel = labels.ExitLabel
	return cfg
}

type unavailableTrayController struct {
	mu     sync.RWMutex
	labels Labels
}

func (u *unavailableTrayController) Show() error {
	return ErrUnavailable
}

func (u *unavailableTrayController) Hide() {}

func (u *unavailableTrayController) SetLabels(labels Labels) {
	u.mu.Lock()
	u.labels = normalizeLabels(labels)
	u.mu.Unlock()
}

func (u *unavailableTrayController) Visible() bool {
	return false
}

func (u *unavailableTrayController) Close() {}

type icoDirEntry struct {
	Width      int
	Height     int
	ColorCount byte
	Reserved   byte
	Planes     uint16
	BitCount   uint16
	Size       uint32
	Offset     uint32
}

func parseICODirectory(data []byte) ([]icoDirEntry, error) {
	if len(data) < 6 {
		return nil, errInvalidICO
	}
	reserved := binary.LittleEndian.Uint16(data[0:2])
	typ := binary.LittleEndian.Uint16(data[2:4])
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if reserved != 0 || typ != 1 || count <= 0 {
		return nil, errInvalidICO
	}
	headerEnd := 6 + count*16
	if len(data) < headerEnd {
		return nil, errInvalidICO
	}

	entries := make([]icoDirEntry, 0, count)
	for i := 0; i < count; i++ {
		off := 6 + i*16
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		h := int(data[off+1])
		if h == 0 {
			h = 256
		}
		entry := icoDirEntry{
			Width:      w,
			Height:     h,
			ColorCount: data[off+2],
			Reserved:   data[off+3],
			Planes:     binary.LittleEndian.Uint16(data[off+4 : off+6]),
			BitCount:   binary.LittleEndian.Uint16(data[off+6 : off+8]),
			Size:       binary.LittleEndian.Uint32(data[off+8 : off+12]),
			Offset:     binary.LittleEndian.Uint32(data[off+12 : off+16]),
		}
		if entry.Size == 0 || uint64(entry.Offset)+uint64(entry.Size) > uint64(len(data)) {
			return nil, errInvalidICO
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func buildGroupIconDir(entries []icoDirEntry) []byte {
	count := len(entries)
	if count > 0xffff {
		count = 0xffff
	}
	buf := make([]byte, 6+count*14)
	binary.LittleEndian.PutUint16(buf[0:2], 0)
	binary.LittleEndian.PutUint16(buf[2:4], 1)
	binary.LittleEndian.PutUint16(buf[4:6], uint16(count))
	for i := 0; i < count; i++ {
		e := entries[i]
		off := 6 + i*14
		w := byte(e.Width)
		if e.Width >= 256 {
			w = 0
		}
		h := byte(e.Height)
		if e.Height >= 256 {
			h = 0
		}
		buf[off] = w
		buf[off+1] = h
		buf[off+2] = e.ColorCount
		buf[off+3] = e.Reserved
		binary.LittleEndian.PutUint16(buf[off+4:off+6], e.Planes)
		binary.LittleEndian.PutUint16(buf[off+6:off+8], e.BitCount)
		binary.LittleEndian.PutUint32(buf[off+8:off+12], e.Size)
		binary.LittleEndian.PutUint16(buf[off+12:off+14], uint16(i+1))
	}
	return buf
}

func selectBestICOEntry(entries []icoDirEntry, targetW, targetH int) icoDirEntry {
	best := entries[0]
	bestScore := icoEntryScore(best, targetW, targetH)
	for _, e := range entries[1:] {
		sc := icoEntryScore(e, targetW, targetH)
		if sc < bestScore || (sc == bestScore && e.BitCount > best.BitCount) {
			best = e
			bestScore = sc
		}
	}
	return best
}

func icoEntryScore(e icoDirEntry, targetW, targetH int) int {
	dw := e.Width - targetW
	if dw < 0 {
		dw = -dw * 2
	}
	dh := e.Height - targetH
	if dh < 0 {
		dh = -dh * 2
	}
	return dw + dh
}
