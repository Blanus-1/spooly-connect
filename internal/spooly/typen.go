package spooly

// Geraetecode ist die Antwort auf die Code-Anfrage (RFC 8628).
type Geraetecode struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

type tokenAntwort struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

// Tokens liegen als Datei im Datenordner, nur für den Prozess lesbar.
type Tokens struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Ablauf  int64  `json:"expires_at"`
}

// Drucker ist die Nutzlast von POST /printers (2a).
type Drucker struct {
	Key      string  `json:"key"`
	Name     string  `json:"name"`
	Hostname *string `json:"hostname"`
	Firmware string  `json:"firmware"`
	Model    string  `json:"model"`
	Serial   string  `json:"serial"`
}

type AnmeldeAntwort struct {
	PrinterID string `json:"printer_id"`
	Status    string `json:"status"`
}

// Kopf ist ein Eintrag aus heads_state, also ein Platz.
type Kopf struct {
	Type      string   `json:"type"`
	Vendor    string   `json:"vendor,omitempty"`
	Color     string   `json:"color,omitempty"`
	Exist     bool     `json:"exist"`
	TagUID    string   `json:"tag_uid,omitempty"`
	FullG     *float64 `json:"full_g,omitempty"`
	NominalG  *float64 `json:"nominal_g,omitempty"`
	ConsumedG *float64 `json:"consumed_g,omitempty"`
}

type Live struct {
	State         string  `json:"state"`
	Filename      string  `json:"filename"`
	Progress      float64 `json:"progress"`
	PrintDuration int64   `json:"print_duration"`
	RemainMinutes int64   `json:"remain_minutes"`
	ActiveHead    int     `json:"active_head"`
}

// Gemessen ist der Verbrauch eines Platzes in einem Druck.
type Gemessen struct {
	Platz  int     `json:"platz"`
	Gramm  float64 `json:"gramm"`
	Quelle string  `json:"quelle"`
}

type Metadaten struct {
	FilamentType         string   `json:"filament_type,omitempty"`
	FilamentWeightTotalG *float64 `json:"filament_weight_total_g,omitempty"`
	FilamentColors       []string `json:"filament_colors,omitempty"`
}

// Auftrag ist ein beendeter Druck in der Stand-Meldung.
type Auftrag struct {
	JobID          string     `json:"job_id"`
	Filename       string     `json:"filename"`
	Status         string     `json:"status"`
	StartTime      int64      `json:"start_time"`
	EndTime        int64      `json:"end_time"`
	PrintDuration  int64      `json:"print_duration"`
	FilamentUsedMM *float64   `json:"filament_used_mm,omitempty"`
	Metadata       *Metadaten `json:"metadata,omitempty"`
	Gemessen       []Gemessen `json:"gemessen,omitempty"`
}

// Stand ist die Nutzlast von POST /printers/{key}/state (2b).
type Stand struct {
	Firmware     string    `json:"firmware"`
	ToolCount    int       `json:"tool_count"`
	PrinterState string    `json:"printer_state"`
	HeadsState   []Kopf    `json:"heads_state"`
	Live         *Live     `json:"live,omitempty"`
	Jobs         []Auftrag `json:"jobs,omitempty"`
}

type StandAntwort struct {
	OK    bool `json:"ok"`
	New   int  `json:"new"`
	Total int  `json:"total"`
}
