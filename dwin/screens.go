package dwin

import (
	"encoding/json"
	"fmt"
	"os"
)

// Screens is the runtime half of the generated ui.json: page ID -> background ICL.
// It keeps page/ICL selection out of the application.
type Screens struct {
	Pages map[uint16]uint16
	// WorkPage is the first application page when the compiler generated a boot splash
	// on page 0; zero when the project has none.
	WorkPage uint16
}

type screensFile struct {
	Pages  map[string]uint16 `json:"pages"`
	Splash *struct {
		WorkPage uint16 `json:"work_page"`
	} `json:"splash"`
}

// LoadScreens reads ui.json written next to DWIN_SET by adv.WriteDWINSet.
func LoadScreens(path string) (*Screens, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseScreens(data)
}

// ParseScreens decodes a ui.json manifest already in memory.
func ParseScreens(data []byte) (*Screens, error) {
	var raw screensFile
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("ui.json: %w", err)
	}
	s := &Screens{Pages: make(map[uint16]uint16, len(raw.Pages))}
	if raw.Splash != nil {
		s.WorkPage = raw.Splash.WorkPage
	}
	for key, icl := range raw.Pages {
		var page uint16
		if _, err := fmt.Sscanf(key, "%d", &page); err != nil {
			return nil, fmt.Errorf("ui.json: page %q: %w", key, err)
		}
		s.Pages[page] = icl
	}
	return s, nil
}

// ShowWorkPage leaves the optional boot splash and shows the application's first page.
func (s *Screens) ShowWorkPage(d *Display) error {
	page := s.WorkPage
	if page == 0 {
		if _, ok := s.Pages[0]; ok {
			page = 1
		}
	}
	return s.ShowPage(d, page)
}

// ShowPage selects the page's background library and then the page. Pages without an
// entry (the generated notice page) keep the current library.
func (s *Screens) ShowPage(d *Display, page uint16) error {
	icl, ok := s.Pages[page]
	if !ok {
		return d.SetPage(page)
	}
	return d.ShowPage(page, icl)
}
