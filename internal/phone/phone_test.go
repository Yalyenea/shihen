package phone

import (
	"testing"
	"time"
)

func TestNetworkCounters(t *testing.T) {
	before := reading{Rx: 120, Tx: 40, at: time.Now()}
	after := reading{Rx: 420, Tx: 10, at: before.at.Add(2 * time.Second)}
	if p := after.point(before); p.RxBPS == nil || *p.RxBPS != 150 || p.TxBPS != nil || p.CPUPct != nil {
		t.Fatal(p)
	}
	if p := after.point(reading{}); p.RxBPS != nil || p.TxBPS != nil {
		t.Fatal("used boot totals as a rate")
	}
	after.at = before.at.Add(time.Minute)
	if p := after.point(before); p.RxBPS != nil {
		t.Fatal("rate across suspend")
	}
}
