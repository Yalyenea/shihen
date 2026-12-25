package collector

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"
)

func TestCompositorReplies(t *testing.T) {
	for _, sway := range []bool{false, true} {
		var request, reply bytes.Buffer
		if sway {
			body := `{"nodes":[{"floating_nodes":[{"focused":true,"pid":42,"window_properties":{"class":"editor"},"name":"example"}]}]}`
			reply.WriteString("i3-ipc")
			binary.Write(&reply, binary.NativeEndian, uint32(len(body)))
			binary.Write(&reply, binary.NativeEndian, uint32(4))
			reply.WriteString(body)
		} else {
			reply.WriteString(`{"pid":42,"class":"editor","title":"example"}`)
		}
		f, err := queryWindow(struct {
			io.Reader
			io.Writer
		}{&reply, &request}, sway, func(pid int) string {
			if pid != 42 {
				t.Fatal(pid)
			}
			return "exe:test"
		})
		if err != nil || f.ResourceID != "exe:test" || f.AppID != "editor" || f.ObservedAt.IsZero() {
			t.Fatal("invalid foreground")
		}
		if sway && (request.Len() != 14 || request.String()[:6] != "i3-ipc" || binary.NativeEndian.Uint32(request.Bytes()[10:]) != 4) {
			t.Fatal("Sway request")
		}
		if !sway && request.String() != "j/activewindow" {
			t.Fatal("Hyprland request")
		}
	}
}
