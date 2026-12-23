package agent

import (
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/devin740/LinkRadar/internal/fetch"
)

func TestSyntheticResolver(t *testing.T) {
	fake := netip.MustParseAddr("198.18.0.12")
	public := netip.MustParseAddr("93.184.216.34")
	d := &dnsFallback{cache: map[string]dnsRecord{"example.org": {[]netip.Addr{public}, time.Now().Add(time.Hour)}}}
	test := func(host string, ips []netip.Addr, want netip.Addr) {
		t.Helper()
		got, err := d.resolve(t.Context(), host, ips)
		if err != nil || len(got) == 0 || got[0] != want {
			t.Fatal(host, got, err)
		}
	}
	test("example.org", []netip.Addr{fake}, fake)
	if !d.detected() {
		t.Fatal("not detected")
	}
	d.enabled.Store(true)
	test("example.org", []netip.Addr{fake}, public)
	test("example.org", []netip.Addr{fake, public}, fake)
	test("example.org", []netip.Addr{netip.MustParseAddr("10.2.3.4")}, netip.MustParseAddr("10.2.3.4"))
	test("198.18.0.12", []netip.Addr{fake}, fake)
	test("home.lan", []netip.Addr{fake}, fake)
	d.enabled.Store(false)
	test("example.org", []netip.Addr{fake}, fake)
}
func TestDNSAnswers(t *testing.T) {
	for _, addr := range []string{"127.0.0.1", "169.254.169.254", "198.19.1.2", "::1", "0.0.0.0", "93.184.216.34"} {
		body := `{"Status":0,"Question":{"name":"example.org.","type":1},"Answer":[{"type":1,"data":"1.1.1.1"},{"type":1,"data":"` + addr + `"}]}`
		_, err := readDNS("example.org", strings.NewReader(body))
		if (err == nil) != (addr == "93.184.216.34") {
			t.Fatal(addr, err)
		}
		if _, err = readDNS("other.org", strings.NewReader(body)); err == nil {
			t.Fatal("wrong question accepted")
		}
	}
}
func TestLiveDNS(t *testing.T) {
	if os.Getenv("LR_LIVE_DNS") != "1" {
		t.Skip("requires opt-in to test HTTPS DNS")
	}
	d := new(dnsFallback)
	d.enabled.Store(true)
	f := fetch.New(nil, 1<<20, "LinkRadar Desktop", false)
	f.SyntheticDNS = d.resolve
	for _, host := range []string{"api.github.com", "releases.ubuntu.com", "download.blender.org"} {
		t.Run(host, func(t *testing.T) {
			ips, e := net.DefaultResolver.LookupNetIP(t.Context(), "ip", host)
			t.Log(ips, e)
			lookup, err := d.resolve(t.Context(), host, ips)
			t.Log(lookup, err)
			_, err = f.Do(t.Context(), "https://"+host+"/", fetch.Options{Timeout: time.Second * 10})
			if err != nil {
				t.Error(err)
			}
		})
	}
}
