package diagnose

import (
	"bytes"
	"fmt"
	"testing"
)

// bigLog は、よくある警告の行で膨らませた、約10MBのログを作る。
func bigLog(rate string) []byte {
	head := log(version, "video settings reset:\n\tbase resolution:   1920x1080\n\toutput resolution: 1920x1080\n\tfps:               60/1", scene("    - source: '画面' (game_capture)"), stream).Data
	b := bytes.NewBuffer(head)
	for i := 0; b.Len() < 10<<20; i++ {
		fmt.Fprintf(b, "20:%02d:%02d.%03d: [ffmpeg muxer: 'C:\\Users\\testuser\\Videos'] packet %d arrived late, buffering\n", i/60000%60, i/1000%60, i%1000, i)
	}
	b.Write(log(stream, "Output 'simple_stream': Number of lagged frames due to rendering lag/stalls: 5 ("+rate+"%)").Data)
	return b.Bytes()
}

func BenchmarkQ1_Compare10MB(b *testing.B) {
	good, bad := Input{"a", bigLog("0.5")}, Input{"b", bigLog("5.0")}
	b.SetBytes(int64(len(good.Data) + len(bad.Data)))
	for b.Loop() {
		if _, err := Run(good, bad); err != nil {
			b.Fatal(err)
		}
	}
}
