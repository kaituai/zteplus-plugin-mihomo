package firewall

import (
	"reflect"
	"testing"
)

func TestIsValidIPv4CIDR(t *testing.T) {
	valid := []string{
		"1.1.1.1/32",
		"8.8.8.0/24",
		"192.168.5.10/32",
		"10.0.0.0/8",
		"0.0.0.0/0",
	}
	for _, c := range valid {
		if !isValidIPv4CIDR(c) {
			t.Errorf("expected %q to be valid IPv4 CIDR", c)
		}
	}

	invalid := []string{
		"",
		"1.1.1.1",
		"foo.bar/baz",
		"999.1.1.1/32",
		"1.2.3.4/33",
		"2001:db8::/32",
		"1.1.1.1/32; rm -rf /",
		"example.com/path",
	}
	for _, c := range invalid {
		if isValidIPv4CIDR(c) {
			t.Errorf("expected %q to be rejected as invalid IPv4 CIDR", c)
		}
	}
}

func TestDedupeValidCIDRs(t *testing.T) {
	in := []string{
		" 8.8.8.8/32 ",
		"1.1.1.1/32",
		"8.8.8.8/32",
		"bad.cidr/99",
		"2001:db8::/32",
		"9.9.9.9/32",
	}
	exclude := []string{"9.9.9.9/32"}
	got := dedupeValidCIDRs(in, exclude)
	want := []string{"1.1.1.1/32", "8.8.8.8/32"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("dedupeValidCIDRs() = %v, want %v", got, want)
	}
}
