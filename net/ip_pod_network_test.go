package net

import (
	"errors"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
)

// fakePodNetworkInterface describes one interface for the fake interface
// lookups. An address with a prefix length, such as "192.0.2.10/24", becomes a
// *net.IPNet. An address without it becomes a *net.IPAddr.
type fakePodNetworkInterface struct {
	name    string
	addrs   []string
	addrErr error
}

func fakePodNetworkIface(name string, addrs ...string) fakePodNetworkInterface {
	return fakePodNetworkInterface{name: name, addrs: addrs}
}

// fakePodNetworkLookups returns the interface and address lookups for
// getIPForPodNetworkByFamily. The test fails if the addresses of the storage
// network interface are read.
func fakePodNetworkLookups(t *testing.T, ifaces []fakePodNetworkInterface) (func() ([]net.Interface, error), func(net.Interface) ([]net.Addr, error)) {
	t.Helper()
	byName := map[string]fakePodNetworkInterface{}
	netIfaces := make([]net.Interface, 0, len(ifaces))
	for _, iface := range ifaces {
		byName[iface.name] = iface
		netIfaces = append(netIfaces, net.Interface{Name: iface.name})
	}
	listInterfaces := func() ([]net.Interface, error) { return netIfaces, nil }
	listAddrs := func(iface net.Interface) ([]net.Addr, error) {
		if iface.Name == StorageNetworkInterface {
			t.Fatal("storage network interface addresses must never be read")
		}
		fake := byName[iface.Name]
		if fake.addrErr != nil {
			return nil, fake.addrErr
		}
		addrs := make([]net.Addr, 0, len(fake.addrs))
		for _, addr := range fake.addrs {
			if ip, ipNet, err := net.ParseCIDR(addr); err == nil {
				addrs = append(addrs, &net.IPNet{IP: ip, Mask: ipNet.Mask})
				continue
			}
			ip := net.ParseIP(addr)
			if ip == nil {
				t.Fatalf("invalid fake address %q", addr)
			}
			addrs = append(addrs, &net.IPAddr{IP: ip})
		}
		return addrs, nil
	}
	return listInterfaces, listAddrs
}

func TestGetIPForPodNetworkByFamilySelection(t *testing.T) {
	const (
		podIPv4 = "192.0.2.10"
		podIPv6 = "2001:db8::10"
	)
	// Every interface except the storage network interface also has a
	// loopback or link-local address, which is never usable.
	var (
		other     = fakePodNetworkIface("other0", "198.51.100.20/24", "2001:db8:2::20/64")
		storage   = fakePodNetworkIface(StorageNetworkInterface, "198.51.100.10/24", "2001:db8:1::10/64")
		podOnlyV4 = fakePodNetworkIface("pod0", "127.0.0.1/8", "fe80::1", "192.0.2.10/24")
		podOnlyV6 = fakePodNetworkIface("pod0", "127.0.0.1/8", "fe80::1", "2001:db8::10/64")
		podDualV4 = fakePodNetworkIface("pod0", "127.0.0.1/8", "fe80::1", "192.0.2.10/24", "2001:db8::10")
		podDualV6 = fakePodNetworkIface("pod0", "127.0.0.1/8", "fe80::1", "2001:db8::10/64", "192.0.2.10")
		otherErr  = fakePodNetworkInterface{name: "other0", addrErr: errors.New("address enumeration failed")}
	)
	const (
		noIPv4 = "no usable ipv4 address on POD_IP interface pod0"
		noIPv6 = "no usable ipv6 address on POD_IP interface pod0"
	)
	testCases := []struct {
		name     string
		family   IPFamily
		podIP    string
		ifaces   []fakePodNetworkInterface
		wantIP   string
		wantText string
	}{
		{name: "ipv4/pod ipv4/single-stack", family: IPFamilyIPv4, podIP: podIPv4, ifaces: []fakePodNetworkInterface{other, podOnlyV4}, wantIP: podIPv4},
		{name: "ipv4/pod ipv4/single-stack/storage", family: IPFamilyIPv4, podIP: podIPv4, ifaces: []fakePodNetworkInterface{storage, other, podOnlyV4}, wantIP: podIPv4},
		{name: "ipv4/pod ipv4/dual-stack", family: IPFamilyIPv4, podIP: podIPv4, ifaces: []fakePodNetworkInterface{other, podDualV4}, wantIP: podIPv4},
		{name: "ipv4/pod ipv4/dual-stack/storage", family: IPFamilyIPv4, podIP: podIPv4, ifaces: []fakePodNetworkInterface{storage, other, podDualV4}, wantIP: podIPv4},
		{name: "ipv4/pod ipv6/single-stack", family: IPFamilyIPv4, podIP: podIPv6, ifaces: []fakePodNetworkInterface{other, podOnlyV6}, wantText: noIPv4},
		{name: "ipv4/pod ipv6/single-stack/storage", family: IPFamilyIPv4, podIP: podIPv6, ifaces: []fakePodNetworkInterface{storage, other, podOnlyV6}, wantText: noIPv4},
		{name: "ipv4/pod ipv6/dual-stack", family: IPFamilyIPv4, podIP: podIPv6, ifaces: []fakePodNetworkInterface{other, podDualV6}, wantIP: podIPv4},
		{name: "ipv4/pod ipv6/dual-stack/storage", family: IPFamilyIPv4, podIP: podIPv6, ifaces: []fakePodNetworkInterface{storage, other, podDualV6}, wantIP: podIPv4},
		{name: "ipv6/pod ipv4/single-stack", family: IPFamilyIPv6, podIP: podIPv4, ifaces: []fakePodNetworkInterface{other, podOnlyV4}, wantText: noIPv6},
		{name: "ipv6/pod ipv4/single-stack/storage", family: IPFamilyIPv6, podIP: podIPv4, ifaces: []fakePodNetworkInterface{storage, other, podOnlyV4}, wantText: noIPv6},
		{name: "ipv6/pod ipv4/dual-stack", family: IPFamilyIPv6, podIP: podIPv4, ifaces: []fakePodNetworkInterface{other, podDualV4}, wantIP: podIPv6},
		{name: "ipv6/pod ipv4/dual-stack/storage", family: IPFamilyIPv6, podIP: podIPv4, ifaces: []fakePodNetworkInterface{storage, other, podDualV4}, wantIP: podIPv6},
		{name: "ipv6/pod ipv6/single-stack", family: IPFamilyIPv6, podIP: podIPv6, ifaces: []fakePodNetworkInterface{other, podOnlyV6}, wantIP: podIPv6},
		{name: "ipv6/pod ipv6/single-stack/storage", family: IPFamilyIPv6, podIP: podIPv6, ifaces: []fakePodNetworkInterface{storage, other, podOnlyV6}, wantIP: podIPv6},
		{name: "ipv6/pod ipv6/dual-stack", family: IPFamilyIPv6, podIP: podIPv6, ifaces: []fakePodNetworkInterface{other, podDualV6}, wantIP: podIPv6},
		{name: "ipv6/pod ipv6/dual-stack/storage", family: IPFamilyIPv6, podIP: podIPv6, ifaces: []fakePodNetworkInterface{storage, other, podDualV6}, wantIP: podIPv6},
		{name: "ipv4/address error on other interface is skipped", family: IPFamilyIPv4, podIP: podIPv4, ifaces: []fakePodNetworkInterface{otherErr, podOnlyV4}, wantIP: podIPv4},
		{name: "ipv6/address error on other interface is skipped", family: IPFamilyIPv6, podIP: podIPv4, ifaces: []fakePodNetworkInterface{storage, otherErr, podDualV4}, wantIP: podIPv6},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			listInterfaces, listAddrs := fakePodNetworkLookups(t, tc.ifaces)
			ip, err := getIPForPodNetworkByFamily(tc.family, tc.podIP, listInterfaces, listAddrs)
			if tc.wantText == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.wantIP, ip)
				return
			}
			assert.ErrorContains(t, err, tc.wantText, "other and storage network addresses must not be selected")
			assert.Empty(t, ip)
		})
	}
}

func TestGetIPForPodNetworkByFamilyErrors(t *testing.T) {
	errListInterfaces := errors.New("interface enumeration failed")
	errListAddrs := errors.New("address enumeration failed")
	testCases := []struct {
		name             string
		family           IPFamily
		podIP            string
		ifaces           []net.Interface
		listErr          error
		addrErr          error
		wantErr          error
		wantText         string
		failBeforeListIf bool
	}{
		{name: "empty POD_IP with storage", family: IPFamilyIPv4, ifaces: []net.Interface{{Name: StorageNetworkInterface}}, wantText: "without POD_IP", failBeforeListIf: true},
		{name: "empty POD_IP IPv6", family: IPFamilyIPv6, wantText: "without POD_IP", failBeforeListIf: true},
		{name: "invalid POD_IP", family: IPFamilyIPv4, podIP: "invalid", wantText: "invalid POD_IP", failBeforeListIf: true},
		{name: "unusable POD_IP", family: IPFamilyIPv6, podIP: "fe80::1", wantText: "invalid POD_IP", failBeforeListIf: true},
		{name: "invalid family", family: IPFamily("bogus"), podIP: "192.0.2.10", wantText: "invalid explicit IP family", failBeforeListIf: true},
		{name: "unspecified family", family: IPFamilyUnspecified, podIP: "192.0.2.10", wantText: "invalid explicit IP family", failBeforeListIf: true},
		{name: "interface error", family: IPFamilyIPv4, podIP: "192.0.2.10", listErr: errListInterfaces, wantErr: errListInterfaces},
		{name: "address error on the only interface", family: IPFamilyIPv6, podIP: "2001:db8::10", ifaces: []net.Interface{{Name: "pod0"}}, addrErr: errListAddrs, wantText: "cannot find pod-network interface"},
		{name: "POD_IP interface absent", family: IPFamilyIPv4, podIP: "192.0.2.10", ifaces: []net.Interface{{Name: "other0"}}, wantText: "cannot find pod-network interface"},
		{name: "POD_IP on storage is not pod context", family: IPFamilyIPv4, podIP: "192.0.2.10", ifaces: []net.Interface{{Name: StorageNetworkInterface}}, wantText: "cannot find pod-network interface"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ip, err := getIPForPodNetworkByFamily(tc.family, tc.podIP, func() ([]net.Interface, error) {
				if tc.failBeforeListIf {
					t.Fatal("invalid or missing input must fail before interface enumeration")
				}
				return tc.ifaces, tc.listErr
			}, func(iface net.Interface) ([]net.Addr, error) {
				if iface.Name == StorageNetworkInterface {
					t.Fatal("storage network interface must never be read")
				}
				return []net.Addr{&net.IPNet{IP: net.ParseIP("198.51.100.20")}}, tc.addrErr
			})
			assert.ErrorContains(t, err, tc.wantText)
			assert.Empty(t, ip)
			if tc.wantErr != nil {
				assert.ErrorIs(t, err, tc.wantErr)
			}
		})
	}
}

func TestGetIPForPodNetworkByFamilyPrimaryAddress(t *testing.T) {
	podIP := "2001:0db8:0:0:0:0:0:0010"
	ip, err := getIPForPodNetworkByFamily(IPFamilyIPv6, podIP, func() ([]net.Interface, error) {
		return []net.Interface{{Name: "pod0"}}, nil
	}, func(net.Interface) ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("2001:db8::20")}, &net.IPAddr{IP: net.ParseIP(podIP)}}, nil
	})
	assert.NoError(t, err)
	assert.Equal(t, net.ParseIP(podIP).String(), ip, "want the canonical POD_IP rather than another address of the same family")
}

func TestGetIPForPodNetworkByFamilyReadsPodIPFromEnv(t *testing.T) {
	t.Setenv(EnvPodIP, "")
	ip, err := GetIPForPodNetworkByFamily(IPFamilyIPv4)
	assert.ErrorContains(t, err, "without POD_IP")
	assert.Empty(t, ip)
}
