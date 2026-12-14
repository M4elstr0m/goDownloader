package netstats

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

const (
	ifRowSize   = 860
	offType     = 516
	offOper     = 544
	offInOctets = 552
	offOutOcts  = 576
	typeLoop    = 24
)

var (
	iphlpapi   = syscall.NewLazyDLL("iphlpapi.dll")
	getIfTable = iphlpapi.NewProc("GetIfTable")
)

// Octet counters of MIB_IFROW are 32 bit and wrap; callers compute deltas modulo 2^32.
func Read() (Counters, error) {
	var size uint32
	getIfTable.Call(0, uintptr(unsafe.Pointer(&size)), 0)
	if size == 0 {
		return Counters{}, ErrUnsupported
	}
	buf := make([]byte, size)
	if r, _, _ := getIfTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0); r != 0 {
		return Counters{}, ErrUnsupported
	}
	n := int(binary.LittleEndian.Uint32(buf))
	var rx, tx uint64
	for i := 0; i < n; i++ {
		row := buf[4+i*ifRowSize:]
		if len(row) < ifRowSize {
			break
		}
		if binary.LittleEndian.Uint32(row[offType:]) == typeLoop {
			continue
		}
		if oper := binary.LittleEndian.Uint32(row[offOper:]); oper != 4 && oper != 5 {
			continue
		}
		rx += uint64(binary.LittleEndian.Uint32(row[offInOctets:]))
		tx += uint64(binary.LittleEndian.Uint32(row[offOutOcts:]))
	}
	return Counters{Rx: rx, Tx: tx}, nil
}
