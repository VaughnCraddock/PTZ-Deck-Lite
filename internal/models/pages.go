package models

// The active page's buttons live only in Settings.Buttons. Inactive pages
// keep their own artwork and macros here for persistence and backup.
type DeckPage struct {
	ID      int       `json:"id"`
	Name    string    `json:"name"`
	Buttons []*Button `json:"buttons,omitempty"`
}

// Validate the same page invariants for disk loads and backup imports.
func (s *Settings) ValidPages() bool {
	if len(s.DeckPages) == 0 {
		return s.ActivePage == 0
	}
	if s.DeckPages[0].ID != 0 {
		return false
	}
	seen := make(map[int]bool, len(s.DeckPages))
	for _, p := range s.DeckPages {
		if p.ID < 0 || seen[p.ID] || p.Name == "" || (p.ID == s.ActivePage && len(p.Buttons) > 0) {
			return false
		}
		seen[p.ID] = true
		for _, b := range p.Buttons {
			if b == nil {
				return false
			}
		}
	}
	return seen[s.ActivePage]
}

func (s *Settings) PageList() []DeckPage {
	if len(s.DeckPages) == 0 {
		return []DeckPage{{Name: "Home"}}
	}
	pages := append([]DeckPage(nil), s.DeckPages...)
	for i := range pages {
		pages[i].Buttons = nil
	}
	return pages
}

func (s *Settings) PageIndex(id int) int {
	for i, p := range s.DeckPages {
		if p.ID == id {
			return i
		}
	}
	return -1
}

func (s *Settings) SelectPage(index int) {
	current := s.PageIndex(s.ActivePage)
	if current == index {
		return
	}
	s.DeckPages[current].Buttons = s.Buttons
	s.ActivePage = s.DeckPages[index].ID
	s.Buttons = s.DeckPages[index].Buttons
	if s.Buttons == nil {
		s.Buttons = []*Button{}
	}
	s.DeckPages[index].Buttons = nil
}
