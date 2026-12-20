// Package boot identifies snapshots from a previous system startup.
package boot

import "sync"

var Start = sync.OnceValue(start)
