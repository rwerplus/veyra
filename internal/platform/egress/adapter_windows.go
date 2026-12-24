//go:build windows

package egress

import (
	"net"

	"golang.org/x/sys/windows"
)

func physical(i net.Interface) bool {
	row := windows.MibIfRow2{InterfaceIndex: uint32(i.Index)}
	if windows.GetIfEntry2Ex(windows.MibIfEntryNormalWithoutStatistics, &row) != nil {
		return false
	}
	// MIB_IF_ROW2.InterfaceAndOperStatusFlags.HardwareInterface
	const hardware = 1
	return row.InterfaceAndOperStatusFlags&hardware != 0 && (row.Type == windows.IF_TYPE_ETHERNET_CSMACD || row.Type == windows.IF_TYPE_IEEE80211)
}
