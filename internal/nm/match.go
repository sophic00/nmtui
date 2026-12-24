package nm

import (
	"errors"
	"strings"
)

// IsOpenSecurity reports whether a scanned network advertises no security.
func IsOpenSecurity(security string) bool {
	s := strings.TrimSpace(security)
	return s == "" || s == "--" || s == "open"
}

// IsEnterprise reports whether a scanned network needs 802.1X credentials.
func IsEnterprise(security string) bool {
	return strings.Contains(security, "802.1X")
}

// NeedsPassword reports whether joining takes credentials. Enhanced Open (OWE)
// networks are encrypted but have no password.
func NeedsPassword(security string) bool {
	if IsOpenSecurity(security) {
		return false
	}
	for _, f := range strings.Fields(security) {
		if !strings.HasPrefix(f, "OWE") {
			return true
		}
	}
	return false
}

// ValidatePassword rejects passwords NetworkManager could never use. security
// is a scanned security string or a profile's key-mgmt value. Only WPA1/WPA2
// limit the length; WPA3-only (SAE) and unknown networks just need a value.
func ValidatePassword(security, password string) error {
	if password == "" {
		return errors.New("enter a password")
	}
	if !strings.Contains(security, "WPA1") && !strings.Contains(security, "WPA2") && security != "wpa-psk" {
		return nil
	}
	if len(password) == 64 && strings.Trim(password, "0123456789abcdefABCDEF") == "" {
		return nil // raw 256-bit key
	}
	if len(password) < 8 || len(password) > 63 {
		return errors.New("WPA passwords are 8 to 63 characters long")
	}
	return nil
}

// IsAuthFailure reports whether err looks like a rejected or missing password.
func IsAuthFailure(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "secrets were required") ||
		strings.Contains(msg, "passwords or encryption keys are required") ||
		strings.Contains(msg, pskProp)
}

// CanEditPassword reports whether the profile stores a WPA password.
func (c SavedConnection) CanEditPassword() bool {
	return !c.Resolved || c.KeyMgmt == "wpa-psk" || c.KeyMgmt == "sae"
}

// MatchesSSID reports whether the profile is for ssid. Users can rename
// profiles, so Name is only a fallback for when the SSID lookup failed.
func (c SavedConnection) MatchesSSID(ssid string) bool {
	if ssid == "" || (c.Type != "" && c.Type != "802-11-wireless") {
		return false
	}
	if c.SSID != "" {
		return c.SSID == ssid
	}
	return c.Name == ssid
}

// MatchesAP reports whether the profile can be used for ap. An open network
// reusing the name of a protected one is not the saved network.
func (c SavedConnection) MatchesAP(ap AccessPoint) bool {
	if !c.MatchesSSID(ap.SSID) {
		return false
	}
	if !c.Resolved {
		return true
	}
	protected := c.KeyMgmt != "" && c.KeyMgmt != "owe"
	return protected == NeedsPassword(ap.Security)
}

// FindSaved returns the first profile usable for ap, or nil.
func FindSaved(conns []SavedConnection, ap AccessPoint) *SavedConnection {
	for i := range conns {
		if conns[i].MatchesAP(ap) {
			return &conns[i]
		}
	}
	return nil
}

// AmbiguousBSSID returns ap's BSSID when both an open and a protected network
// use its SSID, so the caller can pin the one the user picked.
func AmbiguousBSSID(aps []AccessPoint, ap AccessPoint) string {
	for _, other := range aps {
		if other.SSID == ap.SSID && NeedsPassword(other.Security) != NeedsPassword(ap.Security) {
			return ap.BSSID
		}
	}
	return ""
}
