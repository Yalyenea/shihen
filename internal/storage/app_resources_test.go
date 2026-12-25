package storage

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestAppWritesAcrossPages(t *testing.T) {
	ctx := t.Context()
	one := openTest(t, ":memory:")
	many := openTest(t, ":memory:")
	var batch domain.Batch
	for i := range 161 {
		r := domain.AppResourceMinute{MinuteMS: int64(i%2) * 60000,
			AppID: fmt.Sprintf("app-%03d", i%47), Name: fmt.Sprintf("App %d", i%4), Samples: 2, ObservedMS: 1000,
			Omitted: domain.ResourceMask(i % 11), CPUMS: 80, GPUMS: 180, MemBytesSum: 1000, MemBytesMax: 700,
			NetRxBytes: 2000, NetTxBytes: 200, DiskReadBytes: 400, DiskWriteBytes: 40}
		batch.AppResources = append(batch.AppResources, r)
	}
	batch.AppResources = append(batch.AppResources, batch.AppResources[0], batch.AppResources[90])
	for _, r := range batch.AppResources {
		if err := one.Write(ctx, domain.Batch{AppResources: []domain.AppResourceMinute{r}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := many.Write(ctx, batch); err != nil {
		t.Fatal(err)
	}
	read := func(s *store) []domain.AppResource {
		t.Helper()
		h, err := s.Read(ctx, domain.Window{Location: time.UTC, ToMS: 120000})
		if err != nil {
			t.Fatal(err)
		}
		return h.SysApps
	}
	want := read(one)
	if got := read(many); len(got) != 47 || !reflect.DeepEqual(want, got) {
		t.Fatal("paged results differ")
	}
	batch.AppResources[len(batch.AppResources)-1].Samples = 0
	if err := many.Write(ctx, batch); err == nil {
		t.Fatal("accepted invalid final page")
	}
	if got := read(many); !reflect.DeepEqual(got, want) {
		t.Fatal("failed page partially committed")
	}
}
