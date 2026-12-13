package adv

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Project is the loaded YAML description.
type Project struct {
	Name             string
	Width, Height    int
	Direction        int
	BackgroundICL    int
	BackgroundICL2   int // optional second page-image library
	BackgroundSplit  int // first page ID that belongs to BackgroundICL2
	IconICL          int
	JPEGQuality      int
	JPEGQualityIcons int
	JPEGMinQuality   int
	AutoSplit        bool
	// ImageLimit is "t5l1" (248 KiB per JPEG) or "t5l2" (760 KiB).
	ImageLimit string
	// NoticePage is the generated "updating" page, nil when disabled.
	NoticePage       *uint16
	NoticeProgressVP uint16
	NoticeTextVP     uint16
	NoticeClearVP    uint16
	// NoticeUnitVP holds the one-character "%" unit; the data widget clips its own unit.
	NoticeUnitVP uint16
	// NoticeText is CP1251 text; NoticeFont 0 keeps the kernel ASCII font, any other id
	// names a generated 8-bit library. NoticeSize must equal that library's cell.
	// NoticeLines is NoticeText split on newlines (at most 3); NoticeDis is the extra px
	// between glyphs.
	NoticeText  string
	NoticeLines []string
	NoticeDis   int
	NoticeFont  int
	NoticeSize  [2]int
	// Splash is the optional boot page generated on page 0: a solid background plus up
	// to six text lines. SplashPage is nil when disabled; the host leaves page 0 with
	// Screens.ShowWorkPage once its UART session is open.
	SplashPage     *uint16
	SplashWorkPage uint16
	SplashTitle    string
	SplashText     string
	SplashLines    []string
	SplashColor    uint16
	SplashBG       uint16
	SplashFont     int
	SplashTextVP   uint16
	SplashClearVP  uint16
	SplashX        int
	SplashY        int
	SplashSize     [2]int
	SplashLineGap  int
	// Theme holds the colours the compiler itself paints with (the "updating" page).
	Theme Theme
	// KeepSlots are flash slots the uploader leaves alone.
	KeepSlots   map[int]bool
	Settings    map[string]any
	Variables   map[uint16]any
	Pages       []Page
	Backgrounds map[int]string
	Icons       map[int]string
	// Fonts are prebuilt libraries (`libraries.fonts`); FontSpecs is the `fonts:` list.
	Fonts     map[int]string
	FontSpecs []FontSpec
	CfgBase   []byte
	BaseDir   string

	// Languages is `languages.table`: language -> key -> text. Widgets say `lang: <key>`
	// and get their VP from LanguageVPs, so switching language is a burst of VP writes.
	Languages   map[string]map[string]string
	LangDefault string
	LangVPBase  uint16
	LangVPWords int
	// Version is one 16-bit word (11109 = v1, month 11, build 9) kept in VersionVP, so a
	// host can ask the panel which build it runs and skip flashing when it matches.
	Version   uint16
	VersionVP uint16
}

// FontSpec is a `fonts:` entry: an already built library file in a flash slot.
type FontSpec struct {
	ID     int    `yaml:"id"`
	File   string `yaml:"file"`
	TTF    string `yaml:"ttf"`
	Width  int    `yaml:"width"`
	Height int    `yaml:"height"`
	// Table selects the encoding of a `ttf:` entry: "cp1251" (default) or "gb2312".
	Table string `yaml:"table"`
}

// Page is one screen.
type Page struct {
	ID      int
	Image   string
	Touch   []map[string]any
	Display []map[string]any
}

// Theme is the look of the screens the compiler generates itself. Colours are RGB565;
// DefaultTheme is the palette every project gets unless `project.theme` overrides it.
type Theme struct {
	BG     uint16 // notice page background
	Accent uint16 // progress bar fill
	Track  uint16 // progress bar trough
	Ink    uint16 // text and the percentage
}

// DefaultTheme is the stock look: near-black blue background, green bar, white text.
func DefaultTheme() Theme {
	return Theme{BG: 0x0841, Accent: 0x07E0, Track: 0x2104, Ink: 0xFFFF}
}

// Has reports whether the compiler paints with this key; a project's theme block also
// carries keys meant for its own asset scripts, which are ignored here.
func (t *Theme) Has(key string) bool {
	switch key {
	case "bg", "accent", "track", "ink":
		return true
	}
	return false
}

// Set assigns one theme colour by its YAML key.
func (t *Theme) Set(key string, v uint16) error {
	switch key {
	case "bg":
		t.BG = v
	case "accent":
		t.Accent = v
	case "track":
		t.Track = v
	case "ink":
		t.Ink = v
	default:
		return fmt.Errorf("unknown theme key %q; known: bg, accent, track, ink", key)
	}
	return nil
}

type rawScreen struct {
	Width  int `yaml:"width"`
	Height int `yaml:"height"`
}

type rawProjectHeader struct {
	Name             string         `yaml:"name"`
	Screen           rawScreen      `yaml:"screen"`
	Direction        int            `yaml:"direction"`
	BackgroundICL    int            `yaml:"background_icl"`
	BackgroundICL2   int            `yaml:"background_icl2"`
	BackgroundSplit  int            `yaml:"background_split"`
	IconICL          int            `yaml:"icon_icl"`
	JPEGQuality      int            `yaml:"jpeg_quality"`
	JPEGQualityIcons int            `yaml:"jpeg_quality_icons"`
	JPEGMinQuality   int            `yaml:"jpeg_min_quality"`
	AutoSplit        bool           `yaml:"auto_split"`
	ImageLimit       string         `yaml:"image_limit"`
	NoticePage       any            `yaml:"notice_page"`
	NoticeProgressVP int            `yaml:"notice_progress_vp"`
	NoticeTextVP     int            `yaml:"notice_text_vp"`
	NoticeClearVP    int            `yaml:"notice_clear_vp"`
	NoticeUnitVP     int            `yaml:"notice_unit_vp"`
	NoticeText       *string        `yaml:"notice_text"`
	NoticeDis        int            `yaml:"notice_dis"`
	NoticeFont       int            `yaml:"notice_font"`
	NoticeSize       []int          `yaml:"notice_size"`
	Splash           map[string]any `yaml:"splash"`
	Version          any            `yaml:"version"`
	VersionVP        int            `yaml:"version_vp"`
	KeepSlots        []int          `yaml:"keep_slots"`
	Theme            map[string]any `yaml:"theme"`
	Settings         map[string]any `yaml:"settings"`
}

type rawLibraries struct {
	Background map[int]string `yaml:"background"`
	Icons      map[int]string `yaml:"icons"`
	Fonts      map[int]string `yaml:"fonts"`
	CfgBase    string         `yaml:"cfg_base"`
}

type rawPage struct {
	ID      int              `yaml:"id"`
	Image   string           `yaml:"image"`
	Touch   []map[string]any `yaml:"touch"`
	Display []map[string]any `yaml:"display"`
}

type rawLanguages struct {
	Default string                       `yaml:"default"`
	VPBase  uint16                       `yaml:"vp_base"`
	VPWords int                          `yaml:"vp_words"`
	Table   map[string]map[string]string `yaml:"table"`
}

type rawFile struct {
	Project   rawProjectHeader `yaml:"project"`
	Variables map[string]any   `yaml:"variables"`
	Libraries rawLibraries     `yaml:"libraries"`
	Fonts     []FontSpec       `yaml:"fonts"`
	Languages rawLanguages     `yaml:"languages"`
	Pages     []rawPage        `yaml:"pages"`
}

// LoadProject reads and validates a project YAML.
func LoadProject(path string) (*Project, error) {
	return loadProject(path, true)
}

// LoadProjectArt reads a project before its art exists: paths are resolved, but the
// images and font libraries are not checked. The painters use it, then the project is
// loaded again with LoadProject so the compiler still sees a complete, validated tree.
func LoadProjectArt(path string) (*Project, error) {
	return loadProject(path, false)
}

func loadProject(path string, checkFiles bool) (*Project, error) {
	blob, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw rawFile
	if err := yaml.Unmarshal(blob, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	p := &Project{
		Name:             raw.Project.Name,
		Width:            raw.Project.Screen.Width,
		Height:           raw.Project.Screen.Height,
		Direction:        raw.Project.Direction,
		BackgroundICL:    raw.Project.BackgroundICL,
		BackgroundICL2:   raw.Project.BackgroundICL2,
		BackgroundSplit:  raw.Project.BackgroundSplit,
		IconICL:          raw.Project.IconICL,
		JPEGQuality:      raw.Project.JPEGQuality,
		JPEGQualityIcons: raw.Project.JPEGQualityIcons,
		JPEGMinQuality:   raw.Project.JPEGMinQuality,
		AutoSplit:        raw.Project.AutoSplit,
		ImageLimit:       strings.ToLower(raw.Project.ImageLimit),
		Settings:         raw.Project.Settings,
		NoticeProgressVP: 0x5F00,
		NoticeTextVP:     0x5F10,
		NoticeClearVP:    0x5E00,
		NoticeUnitVP:     0x5E80,
		NoticeText:       NoticeText,
		Variables:        map[uint16]any{},
		Backgrounds:      map[int]string{},
		Icons:            map[int]string{},
		Fonts:            map[int]string{},
		KeepSlots:        map[int]bool{},
		Theme:            DefaultTheme(),
		BaseDir:          filepath.Dir(path),
	}
	if p.Width == 0 {
		p.Width = 320
	}
	if p.Height == 0 {
		p.Height = 480
	}
	for key, raw := range raw.Project.Theme {
		if !p.Theme.Has(key) {
			continue // the application's own keys (logo, font, ...) are not ours to paint
		}
		c, err := Color(raw)
		if err != nil {
			return nil, fmt.Errorf("theme.%s: %w", key, err)
		}
		if err := p.Theme.Set(key, c); err != nil {
			return nil, err
		}
	}
	if p.BackgroundICL == 0 {
		p.BackgroundICL = 32
	}
	if p.IconICL == 0 {
		p.IconICL = 48
	}
	if p.AutoSplit && p.BackgroundICL2 == 0 {
		if p.BackgroundICL == 33 {
			p.BackgroundICL2 = 34
		} else {
			p.BackgroundICL2 = 33
		}
	}
	if p.BackgroundICL2 != 0 {
		if p.BackgroundICL2 < 16 || p.BackgroundICL2 > 63 {
			return nil, fmt.Errorf("background_icl2 %d out of range 16..63", p.BackgroundICL2)
		}
		if p.BackgroundICL2 == p.BackgroundICL {
			return nil, fmt.Errorf("background_icl2 %d equals background_icl", p.BackgroundICL2)
		}
		if p.BackgroundICL2 == p.IconICL {
			return nil, fmt.Errorf("background_icl2 %d equals icon_icl", p.BackgroundICL2)
		}
		if p.BackgroundSplit <= 0 && !p.AutoSplit {
			return nil, fmt.Errorf("background_split is required when background_icl2 is set")
		}
		for _, spec := range raw.Fonts {
			if spec.ID == p.BackgroundICL2 {
				return nil, fmt.Errorf("background_icl2 %d collides with font %d", p.BackgroundICL2, spec.ID)
			}
		}
	} else if p.BackgroundSplit != 0 {
		return nil, fmt.Errorf("background_split is set but background_icl2 is zero")
	}
	if p.JPEGQuality == 0 {
		p.JPEGQuality = 90
	}
	if p.JPEGQualityIcons == 0 {
		p.JPEGQualityIcons = p.JPEGQuality
	}
	if p.JPEGQuality < 1 || p.JPEGQuality > 100 || p.JPEGQualityIcons < 1 || p.JPEGQualityIcons > 100 {
		return nil, fmt.Errorf("jpeg quality must be 1..100")
	}
	if p.JPEGMinQuality == 0 {
		p.JPEGMinQuality = 60
	}
	if p.JPEGMinQuality < 1 || p.JPEGMinQuality > 100 {
		return nil, fmt.Errorf("jpeg_min_quality must be 1..100")
	}
	if p.ImageLimit == "" {
		p.ImageLimit = "t5l1"
	}
	if p.ImageLimit != "t5l1" && p.ImageLimit != "t5l2" {
		return nil, fmt.Errorf("image_limit must be t5l1 or t5l2")
	}
	if p.NoticeProgressVP == 0 {
		p.NoticeProgressVP = 0x5F00
	}
	if p.NoticeTextVP == 0 {
		p.NoticeTextVP = 0x5F10
	}
	if p.NoticeClearVP == 0 {
		p.NoticeClearVP = 0x5E00
	}
	if p.NoticeUnitVP == 0 {
		p.NoticeUnitVP = 0x5E80
	}
	// notice_page: absent or true -> 250, false/off -> disabled
	switch v := raw.Project.NoticePage.(type) {
	case nil:
		id := uint16(250)
		p.NoticePage = &id
	case bool:
		if v {
			id := uint16(250)
			p.NoticePage = &id
		}
	case string:
		if v != "false" && v != "off" {
			n, err := parseNum(v)
			if err != nil {
				return nil, err
			}
			id := uint16(n)
			p.NoticePage = &id
		}
	default:
		n, err := Num(v)
		if err != nil {
			return nil, err
		}
		id := uint16(n)
		p.NoticePage = &id
	}
	if p.NoticePage != nil && (*p.NoticePage < 1 || *p.NoticePage > 255) {
		return nil, fmt.Errorf("notice_page must be 1..255")
	}
	p.LangVPBase, p.LangVPWords = 0x6000, 40
	if raw.Languages.VPBase != 0 {
		p.LangVPBase = raw.Languages.VPBase
	}
	if raw.Languages.VPWords != 0 {
		p.LangVPWords = raw.Languages.VPWords
	}
	p.Languages = raw.Languages.Table
	if p.Languages != nil {
		p.LangDefault = raw.Languages.Default
		if p.LangDefault == "" {
			names := make([]string, 0, len(p.Languages))
			for name := range p.Languages {
				names = append(names, name)
			}
			sort.Strings(names)
			if len(names) > 0 {
				p.LangDefault = names[0]
			} else {
				p.LangDefault = "en"
			}
		}
		if _, ok := p.Languages[p.LangDefault]; !ok {
			return nil, fmt.Errorf("languages.default %q is not in the table", p.LangDefault)
		}
		// Every language must carry every key used by any language, otherwise switching
		// leaves a stale label in one of them.
		want := map[string]bool{}
		for _, texts := range p.Languages {
			for k := range texts {
				want[k] = true
			}
		}
		for name, texts := range p.Languages {
			for k := range want {
				if _, ok := texts[k]; !ok {
					return nil, fmt.Errorf("language %q misses %q", name, k)
				}
			}
		}
	}
	p.Version, err = parseVersion(raw.Project.Version)
	if err != nil {
		return nil, err
	}
	p.VersionVP = 0x63A0
	if raw.Project.VersionVP != 0 {
		p.VersionVP = uint16(raw.Project.VersionVP)
	}
	if raw.Project.NoticeText != nil {
		p.NoticeText = *raw.Project.NoticeText
	}
	p.NoticeDis = raw.Project.NoticeDis
	p.NoticeFont = raw.Project.NoticeFont
	switch size := raw.Project.NoticeSize; {
	case len(size) == 0:
		p.NoticeSize = [2]int{24, 24}
		if p.NoticeFont != 0 {
			p.NoticeSize = [2]int{16, 16}
		}
	case len(size) == 1:
		p.NoticeSize = [2]int{size[0], size[0]}
	default:
		p.NoticeSize = [2]int{size[0], size[1]}
	}
	for _, ln := range strings.Split(p.NoticeText, "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		p.NoticeLines = append(p.NoticeLines, ln)
	}
	if len(p.NoticeLines) > 3 {
		return nil, fmt.Errorf("notice_text supports at most 3 lines")
	}
	for _, ln := range p.NoticeLines {
		// two lines sit 0x20 words (64 bytes) apart; 30 bytes leaves a gap and cannot
		// overwrite the next line or the dedicated clear/unit VPs
		if n := len(CP1251(ln)); n > 30 {
			return nil, fmt.Errorf("each notice_text line must fit 30 bytes, got %d", n)
		}
	}
	for _, slot := range raw.Project.KeepSlots {
		p.KeepSlots[slot] = true
	}
	for k, v := range raw.Variables {
		vp, err := parseNum(k)
		if err != nil {
			return nil, fmt.Errorf("variables: %w", err)
		}
		p.Variables[uint16(vp)] = v
	}
	for id, rel := range raw.Libraries.Background {
		p.Backgrounds[id] = resolve(p.BaseDir, rel)
	}
	for id, rel := range raw.Libraries.Icons {
		p.Icons[id] = resolve(p.BaseDir, rel)
	}
	for id, rel := range raw.Libraries.Fonts {
		p.Fonts[id] = resolve(p.BaseDir, rel)
	}
	for _, spec := range raw.Fonts {
		if spec.TTF == "" && spec.File == "" {
			return nil, fmt.Errorf("font %d: needs `ttf:` or `file:`", spec.ID)
		}
		if spec.TTF != "" {
			spec.TTF = resolve(p.BaseDir, spec.TTF)
			if checkFiles {
				if _, err := os.Stat(spec.TTF); err != nil {
					return nil, fmt.Errorf("font %d: %w", spec.ID, err)
				}
			}
		}
		if spec.File != "" {
			spec.File = resolve(p.BaseDir, spec.File)
			if checkFiles && spec.TTF == "" {
				st, err := os.Stat(spec.File)
				if err != nil {
					return nil, fmt.Errorf("font %d: %w", spec.ID, err)
				}
				// A stale .bin after changing the cell in the YAML would render garbage instead
				// of failing, so the size must be exactly 256 glyphs of w x h cells.
				w, h := spec.Width, spec.Height
				if w == 0 {
					w = h
				}
				if h == 0 {
					h = w
				}
				if w >= 8 && h >= 8 {
					want := int64(((w+7)/8)*h) * 256
					if st.Size() != want {
						return nil, fmt.Errorf("font %d: %s is %d bytes, want %d for a %dx%d cell",
							spec.ID, filepath.Base(spec.File), st.Size(), want, w, h)
					}
				}
			}
		}
		p.FontSpecs = append(p.FontSpecs, spec)
	}
	if p.NoticeFont != 0 {
		var cell [2]int
		found := false
		for _, spec := range p.FontSpecs {
			if spec.ID == p.NoticeFont {
				// (width, height), each falling back to the other and then to 16
				w, h := spec.Width, spec.Height
				if w == 0 {
					w = h
				}
				if h == 0 {
					h = spec.Width
				}
				if w == 0 {
					w = 16
				}
				if h == 0 {
					h = 16
				}
				cell, found = [2]int{w, h}, true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("notice_font %d has no matching `fonts:` entry", p.NoticeFont)
		}
		// a wrong cell makes the kernel read glyph bytes at the wrong stride (solid blocks)
		if cell != p.NoticeSize {
			return nil, fmt.Errorf("notice_size %v != font %d cell %v", p.NoticeSize,
				p.NoticeFont, cell)
		}
	}
	if raw.Libraries.CfgBase != "" {
		p.CfgBase, err = os.ReadFile(filepath.Join(p.BaseDir, raw.Libraries.CfgBase))
		if err != nil {
			return nil, err
		}
	}
	seenPage := map[int]bool{}
	for _, rp := range raw.Pages {
		page := Page{ID: rp.ID, Image: rp.Image, Touch: rp.Touch, Display: rp.Display}
		if page.ID < 0 || page.ID > 255 {
			return nil, fmt.Errorf("page id %d out of range 0..255", page.ID)
		}
		// two blocks with the same id silently keep the last one; that already cost us a
		// page that looked updated but built as the old layout
		if seenPage[page.ID] {
			return nil, fmt.Errorf("page id %d is defined twice", page.ID)
		}
		seenPage[page.ID] = true
		if page.Image != "" {
			page.Image = filepath.Join(p.BaseDir, page.Image)
			if checkFiles {
				if _, err := os.Stat(page.Image); err != nil {
					return nil, fmt.Errorf("page %d: %w", page.ID, err)
				}
			}
		}
		if err := validatePageTypes(page); err != nil {
			return nil, err
		}
		p.Pages = append(p.Pages, page)
	}
	if len(p.Pages) == 0 {
		return nil, fmt.Errorf("project has no pages")
	}
	if err := p.loadSplash(raw.Project.Splash, seenPage); err != nil {
		return nil, err
	}
	return p, nil
}

// loadSplash validates `project.splash` and fills the generated page 0. The kernel always
// boots page 0, so the compiler draws the boot screen there and page 0 must stay free.
func (p *Project) loadSplash(raw map[string]any, pages map[int]bool) error {
	if len(raw) == 0 {
		return nil
	}
	page, err := NumOr(raw, "page", 0)
	if err != nil {
		return err
	}
	if page != 0 {
		return fmt.Errorf("splash.page must be 0: the kernel always boots page 0")
	}
	if pages[0] {
		return fmt.Errorf("splash uses page 0; move the first project page to id 1")
	}
	work, err := NumOr(raw, "work_page", 1)
	if err != nil {
		return err
	}
	if work == 0 || !pages[work] {
		return fmt.Errorf("splash.work_page %d is not a defined page", work)
	}
	if p.NoticePage != nil && *p.NoticePage == 0 {
		return fmt.Errorf("splash and notice_page cannot both use page 0")
	}
	id := uint16(0)
	p.SplashPage = &id
	p.SplashWorkPage = uint16(work)
	p.SplashTitle = Str(raw, "title", p.Name)
	p.SplashText = Str(raw, "text", "Waiting for the application...")
	p.SplashColor, err = ColorOr(raw, "color", p.Theme.Ink)
	if err != nil {
		return fmt.Errorf("splash.color: %w", err)
	}
	p.SplashBG, err = ColorOr(raw, "bg", p.Theme.BG)
	if err != nil {
		return fmt.Errorf("splash.bg: %w", err)
	}
	p.SplashFont, err = NumOr(raw, "font", 0)
	if err != nil {
		return err
	}
	textVP, err := NumOr(raw, "text_vp", 0x5F60)
	if err != nil {
		return err
	}
	clearVP, err := NumOr(raw, "clear_vp", 0x5EF0)
	if err != nil {
		return err
	}
	p.SplashTextVP, p.SplashClearVP = uint16(textVP), uint16(clearVP)
	p.SplashX, err = NumOr(raw, "x", 20)
	if err != nil {
		return err
	}
	p.SplashY, err = NumOr(raw, "y", p.Height/3)
	if err != nil {
		return err
	}
	switch size := raw["size"].(type) {
	case nil:
	case []any:
		if len(size) != 2 {
			return fmt.Errorf("splash.size must be [width, height]")
		}
		x, err := Num(size[0])
		if err != nil {
			return fmt.Errorf("splash.size: %w", err)
		}
		y, err := Num(size[1])
		if err != nil {
			return fmt.Errorf("splash.size: %w", err)
		}
		p.SplashSize = [2]int{x, y}
	default:
		n, err := Num(size)
		if err != nil {
			return fmt.Errorf("splash.size: %w", err)
		}
		p.SplashSize = [2]int{n, n}
	}
	p.SplashLines = append(p.SplashLines, p.SplashTitle)
	for _, ln := range strings.Split(p.SplashText, "\n") {
		if strings.TrimSpace(ln) != "" {
			p.SplashLines = append(p.SplashLines, ln)
		}
	}
	if len(p.SplashLines) > 4 {
		return fmt.Errorf("splash title+text supports at most 4 lines")
	}
	for _, ln := range p.SplashLines {
		if n := len(CP1251(ln)); n > 30 {
			return fmt.Errorf("each splash line must fit 30 bytes, got %d", n)
		}
		if p.SplashFont == 0 && !isASCII(ln) {
			return fmt.Errorf("splash text is non-ASCII; set splash.font to a generated font")
		}
	}
	p.SplashLineGap, err = NumOr(raw, "line_gap", 0)
	if err != nil {
		return err
	}
	if p.SplashFont != 0 {
		cell, found := fontCell(p.FontSpecs, p.SplashFont)
		if !found {
			return fmt.Errorf("splash.font %d has no matching `fonts:` entry", p.SplashFont)
		}
		if p.SplashSize != [2]int{} && p.SplashSize != cell {
			return fmt.Errorf("splash.size %v != font %d cell %v", p.SplashSize,
				p.SplashFont, cell)
		}
		p.SplashSize = cell
	} else if p.SplashSize == [2]int{} {
		p.SplashSize = [2]int{24, 24}
	}
	if p.SplashLineGap == 0 {
		p.SplashLineGap = p.SplashSize[1] + 8
	}
	if last := int(p.SplashTextVP) + (len(p.SplashLines)-1)*0x20; last >= int(p.LangVPBase) {
		return fmt.Errorf("splash text VPs reach 0x%04X, at/after languages.vp_base "+
			"0x%04X; lower splash.text_vp", last, p.LangVPBase)
	}
	return nil
}

// isASCII reports whether every rune fits the kernel ASCII font (encode mode 2).
func isASCII(s string) bool {
	for _, r := range s {
		if r > 0x7F {
			return false
		}
	}
	return true
}

// fontCell is the (width, height) cell of a `fonts:` entry, each side falling back to the
// other and then to 16.
func fontCell(specs []FontSpec, id int) ([2]int, bool) {
	for _, spec := range specs {
		if spec.ID != id {
			continue
		}
		w, h := spec.Width, spec.Height
		if w == 0 {
			w = h
		}
		if h == 0 {
			h = spec.Width
		}
		if w == 0 {
			w = 16
		}
		if h == 0 {
			h = 16
		}
		return [2]int{w, h}, true
	}
	return [2]int{}, false
}

// validatePageTypes rejects an unknown widget at load time, before any asset work.
func validatePageTypes(page Page) error {
	tables, err := widgetTablesData()
	if err != nil {
		return err
	}
	for _, w := range page.Display {
		if _, _, err := resolveType(w["type"], displayAliases, tables.Display, "display"); err != nil {
			return fmt.Errorf("page %d: %w", page.ID, err)
		}
	}
	for _, w := range page.Touch {
		if kind, _ := w["type"].(string); kind == "key" || kind == "keyboard" || kind == "basic" {
			continue
		}
		if _, _, err := resolveType(w["type"], touchAliases, tables.Touch, "touch"); err != nil {
			return fmt.Errorf("page %d: %w", page.ID, err)
		}
	}
	return nil
}

// LoadProjectScreen loads a project and rewrites its widget coordinates onto a w x h
// canvas. `project.screen` in the YAML is the space the layout was written in; this is
// how one project builds for any panel.
func LoadProjectScreen(path string, w, h int) (*Project, error) {
	p, err := LoadProject(path)
	if err != nil {
		return nil, err
	}
	if err := p.ScalePages(w, h); err != nil {
		return nil, err
	}
	return p, nil
}

// ScalePages scales x/y/area/box from the design canvas onto w x h. Font cells, sizes,
// digit counts and curve scaling stay untouched: only where a widget sits changes.
// Rounding is integer round-half-up, the same expression in all three compilers.
func (p *Project) ScalePages(w, h int) error {
	if w <= 0 || h <= 0 {
		return fmt.Errorf("screen must be WxH with positive numbers, got %dx%d", w, h)
	}
	dw, dh := p.Width, p.Height
	if dw <= 0 || dh <= 0 {
		return fmt.Errorf("project screen %dx%d cannot be scaled", dw, dh)
	}
	if w == dw && h == dh {
		return nil
	}
	scale := func(v any, num, den int) (int, error) {
		n, err := Num(v)
		if err != nil {
			return 0, err
		}
		return (2*n*num + den) / (2 * den), nil
	}
	for i := range p.Pages {
		for _, widgets := range [][]map[string]any{p.Pages[i].Touch, p.Pages[i].Display} {
			for _, widget := range widgets {
				for _, key := range []string{"x", "y"} {
					if value, ok := widget[key]; ok {
						n, err := scale(value, map[string]int{"x": w, "y": h}[key],
							map[string]int{"x": dw, "y": dh}[key])
						if err != nil {
							return fmt.Errorf("page %d %s: %w", p.Pages[i].ID, key, err)
						}
						widget[key] = n
					}
				}
				for _, key := range []string{"area", "box"} {
					box, ok := widget[key].([]any)
					if !ok || len(box) != 4 {
						continue
					}
					out := make([]any, 4)
					for j, axis := range []int{w, h, w, h} {
						den := []int{dw, dh, dw, dh}[j]
						n, err := scale(box[j], axis, den)
						if err != nil {
							return fmt.Errorf("page %d %s: %w", p.Pages[i].ID, key, err)
						}
						out[j] = n
					}
					widget[key] = out
				}
			}
		}
	}
	p.Width, p.Height = w, h
	return nil
}

// NoticeLineVP is the VP holding notice line `index`; lines sit 0x20 apart, which skips
// the graphics command list at +0x10.
func (p *Project) NoticeLineVP(index int) uint16 {
	return p.NoticeTextVP + uint16(index)*0x20
}

// SplashLineVP is the VP holding splash line `index`; same spacing as the notice lines.
func (p *Project) SplashLineVP(index int) uint16 {
	return p.SplashTextVP + uint16(index)*0x20
}

// resolve joins a project-relative path, leaving absolute ones alone.
func resolve(base, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}

func parseNum(v string) (int, error) {
	s := strings.TrimSpace(v)
	if n, err := strconv.ParseInt(s, 0, 64); err == nil {
		return int(n), nil
	}
	return 0, fmt.Errorf("not a number: %q", v)
}

// Num reads a numeric option that may be an int, a float or a string such as "0x1000".
func Num(v any) (int, error) {
	switch t := v.(type) {
	case nil:
		return 0, fmt.Errorf("missing value")
	case int:
		return t, nil
	case int64:
		return int(t), nil
	case float64:
		return int(t), nil
	case string:
		return parseNum(t)
	}
	return 0, fmt.Errorf("expected a number, got %T", v)
}

// NumOr returns the option or a default.
func NumOr(m map[string]any, key string, def int) (int, error) {
	v, ok := m[key]
	if !ok || v == nil {
		return def, nil
	}
	return Num(v)
}

// Bool reads a boolean option.
func Bool(m map[string]any, key string, def bool) bool {
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		return def
	}
	return b
}

// Str reads a string option.
func Str(m map[string]any, key, def string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return def
}

// Color converts "#RRGGBB", "RRGGBB" or an RGB565 int to a panel colour.
func Color(v any) (uint16, error) {
	switch t := v.(type) {
	case nil:
		return 0xFFFF, nil
	case int:
		if t <= 0xFFFF {
			return uint16(t), nil
		}
		return RGB565(uint32(t)), nil
	case string:
		s := strings.TrimPrefix(t, "#")
		if len(s) != 6 {
			return 0, fmt.Errorf("colour must be #RRGGBB, got %q", t)
		}
		n, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			return 0, err
		}
		return RGB565(uint32(n)), nil
	}
	return 0, fmt.Errorf("bad colour %T", v)
}

// ColorOr reads a colour option with a default.
func ColorOr(m map[string]any, key string, def uint16) (uint16, error) {
	if _, ok := m[key]; !ok {
		return def, nil
	}
	return Color(m[key])
}

// Area reads [xs, ys, xe, ye] from an option.
func Area(m map[string]any, key string, def [4]uint16) ([4]uint16, error) {
	raw, ok := m[key].([]any)
	if !ok {
		if def[2] == 0 && def[3] == 0 {
			return def, fmt.Errorf("missing %q", key)
		}
		return def, nil
	}
	if len(raw) != 4 {
		return def, fmt.Errorf("%q needs four values", key)
	}
	var out [4]uint16
	for i, v := range raw {
		n, err := Num(v)
		if err != nil {
			return def, err
		}
		out[i] = uint16(n)
	}
	return out, nil
}

// parseVersion accepts 11109 or "1.11.09" / "1.11.9" and always yields major.mm.bb packed
// into one word, so 11109 (Nov, 9th) sorts above 11101 (Nov, 1st).
func parseVersion(v any) (uint16, error) {
	switch t := v.(type) {
	case nil:
		return 0, nil
	case int:
		return checkVersion(t)
	case int64:
		return checkVersion(int(t))
	case float64:
		if t != float64(int(t)) {
			return 0, fmt.Errorf("version %v is not whole", v)
		}
		return checkVersion(int(t))
	case string:
		parts := strings.Split(strings.ReplaceAll(t, "-", "."), ".")
		var nums []int
		for _, part := range parts {
			if part == "" {
				continue
			}
			n, err := strconv.Atoi(part)
			if err != nil {
				return 0, fmt.Errorf("version %q: %w", t, err)
			}
			nums = append(nums, n)
		}
		if len(nums) == 0 || len(nums) > 3 {
			return 0, fmt.Errorf("version %q must be major[.month[.build]]", t)
		}
		major, month, build := nums[0], 0, 0
		if len(nums) > 1 {
			month = nums[1]
		}
		if len(nums) > 2 {
			build = nums[2]
		}
		if major > 9 || month > 99 || build > 99 {
			return 0, fmt.Errorf("version %q does not fit major.mm.bb", t)
		}
		return uint16(major*10000 + month*100 + build), nil
	default:
		return 0, fmt.Errorf("version %v: unsupported type", v)
	}
}

func checkVersion(v int) (uint16, error) {
	if v < 0 || v > 0xFFFF {
		return 0, fmt.Errorf("version %d must fit one 16-bit word", v)
	}
	return uint16(v), nil
}
