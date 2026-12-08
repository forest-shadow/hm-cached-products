package products

import (
	"fmt"
	"regexp"
)

const (
	productVersion = "v2"
	statsVersion   = "v1"
)

var (
	namespacePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
	statsWindows     = [...]string{"1h", "24h", "7d", "30d", "all"}
)

type productKeys struct{ namespace string }

func newProductKeys(namespace string) (productKeys, error) {
	const op = "redis.products.newProductKeys"
	if !namespacePattern.MatchString(namespace) {
		return productKeys{}, fmt.Errorf("%s: must contain only letters, digits, '-' or '_'", op)
	}
	return productKeys{namespace: namespace}, nil
}

func (b productKeys) product(id int64) string {
	return fmt.Sprintf("%s:product:%s:%d", b.namespace, productVersion, id)
}

func (b productKeys) stats(id int64, window string) string {
	return fmt.Sprintf("%s:product-stats:%s:%d:%s", b.namespace, statsVersion, id, window)
}

func validStatsWindow(window string) bool {
	for _, known := range statsWindows {
		if window == known {
			return true
		}
	}
	return false
}

// invalidationKeys returns the product key and stats keys for all supported windows.
// The order is stable for diagnostics and tests; one Redis DEL handles all six.
func (b productKeys) invalidationKeys(id int64) []string {
	keys := make([]string, 0, 1+len(statsWindows))
	keys = append(keys, b.product(id))
	for _, window := range statsWindows {
		keys = append(keys, b.stats(id, window))
	}
	return keys
}
