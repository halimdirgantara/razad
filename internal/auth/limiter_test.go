package auth

import (
	"testing"
	"time"
)

func TestLimiterMemblokirSetelahBatas(t *testing.T) {
	l := NewLimiter(3, time.Minute)
	mulai := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return mulai }

	kunci := "127.0.0.1|uji@razad.local"
	for i := 0; i < 3; i++ {
		if boleh, _ := l.Allow(kunci); !boleh {
			t.Fatalf("percobaan %d seharusnya boleh", i+1)
		}
		l.Fail(kunci)
	}

	boleh, tunggu := l.Allow(kunci)
	if boleh {
		t.Fatal("percobaan keempat seharusnya diblokir")
	}
	if tunggu <= 0 || tunggu > time.Minute {
		t.Errorf("waktu tunggu aneh: %v", tunggu)
	}

	if boleh, _ := l.Allow("10.0.0.9|lain@razad.local"); !boleh {
		t.Error("kunci lain tidak boleh ikut terblokir")
	}
}

func TestLimiterJendelaLewat(t *testing.T) {
	l := NewLimiter(1, time.Minute)
	sekarang := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return sekarang }

	kunci := "127.0.0.1|uji@razad.local"
	l.Fail(kunci)
	if boleh, _ := l.Allow(kunci); boleh {
		t.Fatal("harus diblokir di dalam jendela")
	}

	sekarang = sekarang.Add(61 * time.Second)
	if boleh, _ := l.Allow(kunci); !boleh {
		t.Error("harus boleh lagi setelah jendela lewat")
	}
}

func TestLimiterResetSetelahSukses(t *testing.T) {
	l := NewLimiter(2, time.Minute)
	kunci := "127.0.0.1|uji@razad.local"
	l.Fail(kunci)
	l.Fail(kunci)
	if boleh, _ := l.Allow(kunci); boleh {
		t.Fatal("harus diblokir sebelum reset")
	}
	l.Reset(kunci)
	if boleh, _ := l.Allow(kunci); !boleh {
		t.Error("reset harus membuka blokir")
	}
	if l.Len() != 0 {
		t.Errorf("kunci tersisa: %d", l.Len())
	}
}
