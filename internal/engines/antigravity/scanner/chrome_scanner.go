package scanner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"switchacc/internal/platform/paths"
)

// ChromeAccountInfo describes a Google account discovered in a local Chrome profile.
type ChromeAccountInfo struct {
	Email      string `json:"email"`
	Name       string `json:"name,omitempty"`
	ProfileDir string `json:"profile_dir,omitempty"`
	AvatarURL  string `json:"avatar_url,omitempty"`
}

var (
	strictEmailRe = regexp.MustCompile(`^[a-zA-Z0-9_.+-]+@[a-zA-Z0-9-]+\.[a-zA-Z0-9-.]+$`)
	findEmailRe   = regexp.MustCompile(`[a-zA-Z0-9_.+-]+@gmail\.com|[a-zA-Z0-9_.+-]+@[a-zA-Z0-9-]+\.[a-zA-Z]{2,}`)
)

// GetDefaultChromeUserDataDir returns the first existing Chrome User Data directory on this machine.
func GetDefaultChromeUserDataDir() string {
	for _, dir := range paths.ChromeUserDataDirs() {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	return ""
}

// IsValidEmail validates an email address while rejecting common asset/image/script filenames.
func IsValidEmail(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || len(s) > 254 {
		return false
	}
	for _, badSuffix := range []string{".png", ".jpg", ".jpeg", ".gif", ".svg", ".webp", ".css", ".js", ".ico"} {
		if strings.HasSuffix(s, badSuffix) {
			return false
		}
	}
	return strictEmailRe.MatchString(s)
}

// ExtractEmailsFromPreferences scans a Chrome Preferences file for valid email addresses.
func ExtractEmailsFromPreferences(prefsPath string) ([]string, error) {
	raw, err := os.ReadFile(prefsPath)
	if err != nil {
		return nil, err
	}
	matches := findEmailRe.FindAllString(string(raw), -1)
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		email := strings.ToLower(strings.TrimSpace(m))
		if !IsValidEmail(email) {
			continue
		}
		if _, dup := seen[email]; dup {
			continue
		}
		seen[email] = struct{}{}
		out = append(out, email)
	}
	sort.Strings(out)
	return out, nil
}

// ScanChromeAccountDetails scans Chrome Local State and profile Preferences for signed-in Google accounts.
func ScanChromeAccountDetails(userDataDir string) ([]ChromeAccountInfo, error) {
	dir := strings.TrimSpace(userDataDir)
	if dir == "" {
		dir = GetDefaultChromeUserDataDir()
	}
	if dir == "" {
		return nil, nil
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, err
	}

	byEmail := make(map[string]ChromeAccountInfo)

	// 1. Parse Local State -> profile.info_cache
	localStatePath := filepath.Join(dir, "Local State")
	if raw, err := os.ReadFile(localStatePath); err == nil {
		var root map[string]any
		if json.Unmarshal(raw, &root) == nil {
			if profileObj, ok := root["profile"].(map[string]any); ok {
				if cacheObj, ok := profileObj["info_cache"].(map[string]any); ok {
					for profileDir, entryAny := range cacheObj {
						entry, ok := entryAny.(map[string]any)
						if !ok {
							continue
						}
						email, _ := entry["user_name"].(string)
						email = strings.ToLower(strings.TrimSpace(email))
						if !IsValidEmail(email) {
							continue
						}
						name, _ := entry["gaia_name"].(string)
						if strings.TrimSpace(name) == "" {
							name, _ = entry["name"].(string)
						}
						avatar, _ := entry["last_downloaded_gaia_picture_url_with_size"].(string)
						byEmail[email] = ChromeAccountInfo{
							Email:      email,
							Name:       strings.TrimSpace(name),
							ProfileDir: profileDir,
							AvatarURL:  strings.TrimSpace(avatar),
						}
					}
				}
			}
		}
	}

	// 2. Scan profile subdirectories (Default, Profile *)
	entries, err := os.ReadDir(dir)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			profName := entry.Name()
			if profName != "Default" && !strings.HasPrefix(profName, "Profile ") {
				continue
			}
			prefsPath := filepath.Join(dir, profName, "Preferences")
			raw, rerr := os.ReadFile(prefsPath)
			if rerr != nil {
				continue
			}
			var prefs map[string]any
			if json.Unmarshal(raw, &prefs) == nil {
				if acctList, ok := prefs["account_info"].([]any); ok {
					for _, itemAny := range acctList {
						item, ok := itemAny.(map[string]any)
						if !ok {
							continue
						}
						email, _ := item["email"].(string)
						email = strings.ToLower(strings.TrimSpace(email))
						if !IsValidEmail(email) {
							continue
						}
						name, _ := item["full_name"].(string)
						avatar, _ := item["picture_url"].(string)
						existing := byEmail[email]
						existing.Email = email
						if existing.Name == "" {
							existing.Name = strings.TrimSpace(name)
						}
						if existing.ProfileDir == "" {
							existing.ProfileDir = profName
						}
						if existing.AvatarURL == "" {
							existing.AvatarURL = strings.TrimSpace(avatar)
						}
						byEmail[email] = existing
					}
				}
			}
			if emails, eerr := ExtractEmailsFromPreferences(prefsPath); eerr == nil {
				for _, email := range emails {
					if _, exists := byEmail[email]; !exists {
						byEmail[email] = ChromeAccountInfo{
							Email:      email,
							ProfileDir: profName,
						}
					}
				}
			}
		}
	}

	result := make([]ChromeAccountInfo, 0, len(byEmail))
	for _, info := range byEmail {
		result = append(result, info)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Email < result[j].Email
	})
	return result, nil
}
