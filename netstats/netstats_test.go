package netstats

import "testing"

const dev = `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:  500  5 0 0 0 0 0 0  500  5 0 0 0 0 0 0
  eth0: 123456789 1000 0 0 0 0 0 0 987654 900 0 0 0 0 0 0
   wg0: 42 1 0 0 0 0 0 0 24 1 0 0 0 0 0 0
`

const route = `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask	MTU	Window	IRTT
wg0	00000000	0100000A	0003	0	0	0	00000000	0	0	0
eth0	0000A8C0	00000000	0001	0	0	100	00FFFFFF	0	0	0
`

func TestProcNetDevAndDefaultRoute(t *testing.T) {
	if got := defaultRouteIface(route); got != "wg0" {
		t.Fatalf("default route interface %q", got)
	}
	rx, tx, ok := parseProcNetDev(dev, "eth0")
	if !ok || rx != 123456789 || tx != 987654 {
		t.Fatalf("%d %d %v", rx, tx, ok)
	}
	if _, _, ok := parseProcNetDev(dev, "nope"); ok {
		t.Fatal("unknown interface found")
	}
	if !virtual("docker0") || !virtual("lo") || virtual("eth0") {
		t.Fatal("virtual interface detection")
	}
}

func TestNetstatIBOutput(t *testing.T) {
	out := "Name  Mtu   Network       Address            Ipkts Ierrs     Ibytes    Opkts Oerrs     Obytes  Coll\nen0   1500  <Link#6>    aa:bb:cc:dd:ee:ff  1000     0    5000000     900     0    1234567     0\nen0   1500  192.168.1     192.168.1.5  1000     -    5000000     900     -    1234567     -\n"
	rx, tx, ok := parseNetstatIB(out, "en0")
	if !ok || rx != 5000000 || tx != 1234567 {
		t.Fatalf("%d %d %v", rx, tx, ok)
	}
}

func TestReadWorksOnThisSystem(t *testing.T) {
	if _, err := Read(); err != nil && err != ErrUnsupported {
		t.Fatal(err)
	}
}
