package localdns

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Read the computer's domain, DNS search policy and active adapter suffixes
// (including VPN connections). Never write DNS, adapters or the hosts file.
func systemSuffixes() []string {
	var domains []string
	var name [256]uint16
	n := uint32(len(name))
	if windows.GetComputerNameEx(windows.ComputerNameDnsDomain, &name[0], &n) == nil {
		domains = append(domains, windows.UTF16ToString(name[:]))
	}
	for _, path := range []string{
		`SYSTEM\CurrentControlSet\Services\Tcpip\Parameters`,
		`SOFTWARE\Policies\Microsoft\Windows NT\DNSClient`,
	} {
		key, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		value, _, _ := key.GetStringValue("SearchList")
		key.Close()
		domains = append(domains, strings.Fields(strings.ReplaceAll(value, ",", " "))...)
	}
	const flags = windows.GAA_FLAG_SKIP_UNICAST | windows.GAA_FLAG_SKIP_ANYCAST | windows.GAA_FLAG_SKIP_MULTICAST | windows.GAA_FLAG_SKIP_DNS_SERVER
	size := uint32(15 << 10)
	for tries := 0; tries < 3 && size > 0 && size <= 4<<20; tries++ {
		buf := make([]byte, size)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, flags, 0, first, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			break
		}
		for a := first; a != nil; a = a.Next {
			if a.OperStatus != windows.IfOperStatusUp || a.IfType == windows.IF_TYPE_SOFTWARE_LOOPBACK {
				continue
			}
			if a.DnsSuffix != nil {
				domains = append(domains, windows.UTF16PtrToString(a.DnsSuffix))
			}
			for suffix := a.FirstDnsSuffix; suffix != nil; suffix = suffix.Next {
				domains = append(domains, windows.UTF16ToString(suffix.String[:]))
			}
		}
		break
	}
	return domains
}
