package nm

type AccessPoint struct {
	InUse    bool
	SSID     string
	BSSID    string
	Mode     string
	Chan     string
	Freq     string
	Rate     string
	Signal   int
	Security string
	// Others holds the remaining access points of the same network (same SSID
	// and same open/protected kind), strongest first.
	Others []AccessPoint
}

type SavedConnection struct {
	Name        string
	UUID        string
	Type        string
	Autoconnect string
	// SSID is the network this profile is for. It can differ from the
	// profile Name when a user renames a connection, so SSID is what
	// access points must be matched against.
	SSID string
	// KeyMgmt is the profile's 802-11-wireless-security.key-mgmt value, empty
	// for open networks. It is only meaningful when Resolved is true.
	KeyMgmt string
	// Resolved reports that SSID and KeyMgmt were read from the profile.
	Resolved bool
}

type ActiveConnection struct {
	Name   string
	UUID   string
	Type   string
	Device string
}

type Status struct {
	WifiEnabled  bool
	State        string
	Connectivity string
}

type WifiState struct {
	Device string
	Active ActiveConnection
	IP     string
	// Metered reports that NetworkManager considers the connection metered.
	Metered bool
	// Devices lists all Wi-Fi interfaces reported by NetworkManager.
	Devices []string
}
