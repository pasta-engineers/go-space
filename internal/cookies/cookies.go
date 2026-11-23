// Package cookies loads the credentials required by the X API.
package cookies

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// Parse reads a Netscape cookie file and returns the authentication cookies.
func Parse(r io.Reader) (map[string]string, error) {
	result := make(map[string]string)
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := scanner.Text()
		line = strings.TrimPrefix(line, "#HttpOnly_")
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 7 {
			continue
		}
		domain := strings.TrimPrefix(strings.ToLower(fields[0]), ".")
		if domain != "x.com" && !strings.HasSuffix(domain, ".x.com") && domain != "twitter.com" && !strings.HasSuffix(domain, ".twitter.com") {
			continue
		}
		if fields[5] == "auth_token" || fields[5] == "ct0" {
			result[fields[5]] = fields[6]
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read cookies: %w", err)
	}
	for _, name := range []string{"auth_token", "ct0"} {
		if result[name] == "" {
			return nil, fmt.Errorf("missing required cookie %s", name)
		}
	}
	return result, nil
}
