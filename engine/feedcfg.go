package engine

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

type Feed struct {
	Enabled  bool   `json:"enabled"`
	URL      string `json:"url"`
	Every    int    `json:"every"`
	Match    string `json:"match"`
	Package  string `json:"package"`
	Existing bool   `json:"existing"`
}

const maxFeeds = 20

func ValidateFeeds(feeds []Feed) error {
	if len(feeds) > maxFeeds {
		return fmt.Errorf("at most %d feeds", maxFeeds)
	}
	for i, f := range feeds {
		u, err := url.Parse(strings.TrimSpace(f.URL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("feed %d: enter an http or https address", i+1)
		}
		if f.Every < 5 || f.Every > 1440 {
			return fmt.Errorf("feed %d: check every 5 to 1440 minutes", i+1)
		}
		if f.Match != "" {
			if _, err := regexp.Compile("(?i)" + f.Match); err != nil {
				return fmt.Errorf("feed %d: invalid pattern: %v", i+1, err)
			}
		}
	}
	return nil
}
