package models

import (
	"strconv"
	"strings"
)

type N4Panel struct {
	Kind  string `json:"kind"`
	Text  string `json:"text,omitempty"`
	Image string `json:"image,omitempty"`
	Tap   string `json:"tap,omitempty"`
	Push  string `json:"push,omitempty"`
}

// ParseN4Action limits single-report controls to discrete actions or a
// complete press/release of an existing key on the current page.
func ParseN4Action(raw string) (string, int, bool) {
	switch raw {
	case StripUnused, StripPressDial, StripStopAll,
		"page-next", "page-prev", "page-go", "home", "atem-cut", "atem-auto":
		return raw, 0, true
	}
	kind, arg, _ := strings.Cut(raw, ":")
	n, err := strconv.Atoi(arg)
	if err != nil || n < 1 {
		return "", 0, false
	}
	switch kind {
	case "button":
		return kind, n, n <= 10
	case "preset-recall":
		return kind, n, n <= 255
	case "atem-program", "atem-preview":
		return kind, n, n <= 8
	}
	return "", 0, false
}

type N4Layout struct {
	Mode     string             `json:"mode"`
	Sections [DialCount]N4Panel `json:"sections"`
	Full     N4Panel            `json:"full"`
	Rotation int                `json:"rotation"`
}

func (n N4Layout) Valid() bool {
	if n.Mode == "" {
		return n == (N4Layout{})
	}
	if n.Mode != "full" && n.Mode != "sections" {
		return false
	}
	if n.Rotation < 0 || n.Rotation > 270 || n.Rotation%90 != 0 {
		return false
	}
	for _, p := range append(n.Sections[:], n.Full) {
		switch p.Kind {
		case "labels", "camera", "text", "image", "clock", "date", "page", "zoom", "status", "program", "preview", "blank":
		default:
			return false
		}
		if _, _, ok := ParseN4Action(p.Tap); !ok && p.Tap != "" && p.Tap != "key" {
			return false
		}
		if _, _, ok := ParseN4Action(p.Push); !ok && p.Push != "" {
			return false
		}
		if len(p.Text) > 160 || len(p.Image) > 256*1024 || (p.Kind == "image" && p.Image == "") {
			return false
		}
	}
	return true
}

// Before custom layouts, the N4 shared the Plus display setting.
func (g StripGestures) N4Display() N4Layout {
	if g.N4.Mode != "" {
		return g.N4
	}
	n := N4Layout{Mode: "sections", Rotation: g.VideoRotation, Full: N4Panel{Kind: "camera"}}
	for i := range n.Sections {
		n.Sections[i].Kind = "labels"
	}
	if g.Video {
		n.Mode = "full"
	}
	return n
}

func (n N4Layout) HasVideo() bool {
	if n.Mode == "full" {
		return n.Full.Kind == "camera"
	}
	for _, p := range n.Sections {
		if p.Kind == "camera" {
			return true
		}
	}
	return false
}
