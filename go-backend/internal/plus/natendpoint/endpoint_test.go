package natendpoint

import "testing"

func TestLegacyCompatibility(t *testing.T) {
	c := Config{}
	if c.Enabled() || c.Validate("10.0.0.2", 0) != nil || c.Host("10.0.0.2") != "10.0.0.2" || c.Port(1234) != 1234 || c.Listener("10.0.0.2", "0.0.0.0") != "10.0.0.2" || c.Listener("", "0.0.0.0") != "0.0.0.0" {
		t.Fatal(c)
	}
}
func TestSeparateEndpoints(t *testing.T) {
	c := Config{"192.0.2.10", 31000, "10.20.150.37"}
	if err := c.Validate("", 30000); err != nil {
		t.Fatal(err)
	}
	if c.Host("") != "192.0.2.10" || c.Port(30000) != 31000 || c.Listener("", "0.0.0.0") != "10.20.150.37" {
		t.Fatal(c)
	}
}
func TestEndpointValidation(t *testing.T) {
	for _, c := range []Config{{DialIP: "192.0.2.10"}, {"127.0.0.1", 31000, "10.0.0.1"}, {"192.0.2.10", 0, "10.0.0.1"}, {"192.0.2.10", 65536, "10.0.0.1"}, {"192.0.2.10", 31000, "::"}, {"example.com", 31000, "10.0.0.1"}} {
		if c.Validate("", 30000) == nil {
			t.Fatalf("accepted %+v", c)
		}
	}
	c := Config{"192.0.2.10", 31000, "10.0.0.1"}
	if c.Validate("10.0.0.2", 30000) == nil || c.Validate("", 0) == nil {
		t.Fatal("accepted conflicting or missing listener")
	}
}
func TestIPv6Join(t *testing.T) {
	c := Config{"2001:db8::1", 1234, "fd00::2"}
	if c.Validate("", 4321) != nil || Join(c.DialIP, c.DialPort) != "[2001:db8::1]:1234" || Join(c.ListenIP, 4321) != "[fd00::2]:4321" {
		t.Fatal(c)
	}
}
