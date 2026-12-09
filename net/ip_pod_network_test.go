package net

import (
	"errors"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
)

// podNetworkTestLookups returns the interface lookups that
// GetIPForPodNetworkByFamily uses, built on the given fake interfaces. An
// interface in addrErrs fails to return its addresses.
func podNetworkTestLookups(ifaces map[string][]string, order []string, addrErrs map[string]error) (func(string) ([]net.Addr, error), func(net.IP) (string, error)) {
	listInterfaces := func() ([]net.Interface, error) {
		netIfaces := make([]net.Interface, 0, len(order))
		for _, name := range order {
			netIfaces = append(netIfaces, net.Interface{Name: name, Flags: net.FlagUp})
		}
		return netIfaces, nil
	}
	listAddrs := func(iface net.Interface) ([]net.Addr, error) {
		if err := addrErrs[iface.Name]; err != nil {
			return nil, err
		}
		addrs := []net.Addr{}
		for _, addr := range ifaces[iface.Name] {
			ip, ipNet, err := net.ParseCIDR(addr)
			if err != nil {
				panic(err)
			}
			addrs = append(addrs, &net.IPNet{IP: ip, Mask: ipNet.Mask})
		}
		return addrs, nil
	}
	interfaceAddrs := func(name string) ([]net.Addr, error) {
		return getInterfaceAddrsWithHooks(name, listInterfaces, listAddrs)
	}
	interfaceNameByIP := func(ip net.IP) (string, error) {
		return getInterfaceNameByIPWithHooks(ip, listInterfaces, listAddrs)
	}
	return interfaceAddrs, interfaceNameByIP
}

func TestGetIPForPodNetworkByFamilySelection(t *testing.T) {
	// The storage network interface is first and holds addresses of both
	// families, but it does not hold POD_IP, so its addresses are never
	// returned. The addresses of broken0 cannot be read, so it is skipped.
	ifaces := map[string][]string{
		StorageNetworkInterface: {"198.51.100.5/24", "2001:db8:1::5/64"},
		"eth0":                  {"fe80::1/64", "192.0.2.10/24", "2001:db8::10/64"},
		"eth1":                  {"203.0.113.7/24"},
	}
	order := []string{StorageNetworkInterface, "broken0", "eth0", "eth1"}
	addrErrs := map[string]error{"broken0": errors.New("synthetic address failure")}

	testCases := []struct {
		name     string
		family   IPFamily
		podIP    string
		expected string
		errText  string
	}{
		{name: "ipv4 POD_IP is returned", family: IPFamilyIPv4, podIP: "192.0.2.10", expected: "192.0.2.10"},
		{name: "ipv6 POD_IP, ipv4 from its interface", family: IPFamilyIPv4, podIP: "2001:0db8::10", expected: "192.0.2.10"},
		{name: "ipv6 POD_IP in canonical form", family: IPFamilyIPv6, podIP: "2001:0db8::10", expected: "2001:db8::10"},
		{name: "ipv4 POD_IP, ipv6 from its interface", family: IPFamilyIPv6, podIP: "192.0.2.10", expected: "2001:db8::10"},
		{name: "no usable address of the family on the POD_IP interface", family: IPFamilyIPv6, podIP: "203.0.113.7",
			errText: `no usable ipv6 address found on pod network for pod IP "203.0.113.7"`},
		{name: "POD_IP on no interface", family: IPFamilyIPv6, podIP: "192.0.2.99",
			errText: `no usable ipv6 address found on pod network for pod IP "192.0.2.99"`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			interfaceAddrs, interfaceNameByIP := podNetworkTestLookups(ifaces, order, addrErrs)
			ip, err := getIPForPodNetwork(testCase.family, testCase.podIP, interfaceAddrs, interfaceNameByIP)
			if testCase.errText != "" {
				assert.EqualError(t, err, testCase.errText)
				assert.Empty(t, ip)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, testCase.expected, ip)
		})
	}
}

func TestGetIPForPodNetworkByFamilyArguments(t *testing.T) {
	testCases := []struct {
		name    string
		family  IPFamily
		podIP   string
		errText string
	}{
		{name: "unspecified family", family: IPFamilyUnspecified, podIP: "192.0.2.10", errText: `invalid explicit IP family ""`},
		{name: "invalid family", family: IPFamily("bogus"), podIP: "192.0.2.10", errText: `invalid explicit IP family "bogus"`},
		{name: "no POD_IP", family: IPFamilyIPv6, errText: "cannot select ipv6 address without POD_IP"},
		{name: "invalid POD_IP", family: IPFamilyIPv4, podIP: "invalid", errText: `invalid POD_IP "invalid"`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv(EnvPodIP, testCase.podIP)
			ip, err := GetIPForPodNetworkByFamily(testCase.family)
			assert.EqualError(t, err, testCase.errText)
			assert.Empty(t, ip)
		})
	}
}
