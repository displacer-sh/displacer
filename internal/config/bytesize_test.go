package config

import "testing"

func TestByteText_Sizes_LargestWholeUnit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		n    int64
		want string
	}{
		{0, "0"},
		{1000, "1000"},
		{1 << 10, "1KB"},
		{64 << 20, "64MB"},
		{20 << 30, "20GB"},
		{3 << 40, "3TB"},
		{(1 << 30) + (1 << 20), "1025MB"},
	} {
		if got := ByteText(tc.n); got != tc.want {
			t.Errorf("ByteText(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

func TestByteSize_UnmarshalText_RoundTripsByteText(t *testing.T) {
	t.Parallel()
	for _, in := range []string{"0", "1KB", "64MB", "20GB", "512MiB"} {
		var b ByteSize
		if err := b.UnmarshalText([]byte(in)); err != nil {
			t.Fatalf("UnmarshalText(%q): %v", in, err)
		}
		var again ByteSize
		if err := again.UnmarshalText([]byte(ByteText(int64(b)))); err != nil || again != b {
			t.Errorf("%q: %d, then %q gave %d (%v)", in, b, ByteText(int64(b)), again, err)
		}
	}
	var b ByteSize
	if err := b.UnmarshalText([]byte("lots")); err == nil {
		t.Error(`UnmarshalText("lots") succeeded, want an error`)
	}
}
