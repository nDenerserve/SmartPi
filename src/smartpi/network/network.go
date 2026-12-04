package network

import (
	"bytes"
	"fmt"
	"log"
	"net"
	"sort"
)

type NetworkInfo struct {
	Name  string   `json:"name"`
	Flags string   `json:"flags"`
	Addrs []string `json:"addrs"`
}

func LocalAddresses() ([]NetworkInfo, error) {

	var networklist []NetworkInfo
	var addrlist []string

	ifaces, err := net.Interfaces()
	if err != nil {
		log.Print(fmt.Errorf("localAddresses: %v\n", err.Error()))
		return nil, err
	}
	for _, i := range ifaces {
		addrs, err := i.Addrs()
		if err != nil {
			log.Print(fmt.Errorf("localAddresses: %v\n", err.Error()))
			return nil, err
		}
		addrlist = nil
		for _, addr := range addrs {
			if ipnet, ok := addr.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
				addrlist = append(addrlist, ipnet.IP.String())
			}
		}
		networklist = append(networklist, NetworkInfo{Name: i.Name, Flags: i.Flags.String(), Addrs: addrlist})
	}
	return networklist, nil
}

func GetLocalIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, address := range addrs {
		// check the address type and if it is not a loopback the display it
		if ipnet, ok := address.(*net.IPNet); ok && !ipnet.IP.IsLoopback() {
			if ipnet.IP.To4() != nil {
				return ipnet.IP.String()
			}
		}
	}
	return ""
}

// getMacAddr gets the MAC hardware
// address of the host machine
func GetMacAddr() (addr string) {
	interfaces, err := net.Interfaces()
	if err == nil {
		for _, i := range interfaces {
			if i.Flags&net.FlagUp != 0 && bytes.Compare(i.HardwareAddr, nil) != 0 {
				// Don't use random as we have a real address
				addr = i.HardwareAddr.String()
				break
			}
		}
	}
	return
}

// GetDeviceMacAddr returns a MAC address that identifies the device and stays
// the same across reboots, independent of which interface is connected.
// eth0 is preferred, then wlan0, otherwise the first suitable interface by
// name, whether it is up or not. Loopback, interfaces without a hardware
// address (VPN/tunnel such as tun0) and locally administered addresses
// (random MACs of Docker, bridges and other virtual interfaces) are skipped.
// It returns an empty string if no suitable interface exists.
func GetDeviceMacAddr() string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	usable := func(i net.Interface) bool {
		if i.Flags&net.FlagLoopback != 0 || len(i.HardwareAddr) != 6 {
			return false
		}
		// Bit 1 of the first octet marks a locally administered (random) address.
		return i.HardwareAddr[0]&0x02 == 0
	}
	byName := make(map[string]net.Interface, len(interfaces))
	var names []string
	for _, i := range interfaces {
		if usable(i) {
			byName[i.Name] = i
			names = append(names, i.Name)
		}
	}
	for _, preferred := range []string{"eth0", "wlan0"} {
		if i, ok := byName[preferred]; ok {
			return i.HardwareAddr.String()
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	return byName[names[0]].HardwareAddr.String()
}
