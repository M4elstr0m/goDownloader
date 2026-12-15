package vault

import (
	"crypto/rand"
	"math/big"
	"os"
	"path/filepath"
	"strings"
)

// RandomName gives three random words joined together, like DuckFishBoat.
func RandomName() string {
	var b strings.Builder
	last := -1
	for i := 0; i < 3; i++ {
		var n int
		for {
			v, err := rand.Int(rand.Reader, big.NewInt(int64(len(words))))
			if err != nil {
				panic(err)
			}
			n = int(v.Int64())
			if n != last {
				break
			}
		}
		last = n
		b.WriteString(words[n])
	}
	return b.String()
}

// NewPath returns dir/RandomName.age, a name no file in dir uses yet.
func NewPath(dir string) string {
	for {
		p := filepath.Join(dir, RandomName()+Extension)
		if _, err := os.Lstat(p); os.IsNotExist(err) {
			return p
		}
	}
}
