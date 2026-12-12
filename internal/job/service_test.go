package job

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeStore keeps jobs in memory so the tests do not need SQLite.
type fakeStore struct {
	jobs  []Job
	runs  []Run
	n     int
	seq   int
	marks int
}

func (f *fakeStore) Create(name, kind string, intervalSeconds int, nextRun time.Time) (*Job, error) {
	f.seq++
	j := Job{
		ID:              "job-" + string(rune('a'+f.seq-1)),
		Name:            name,
		Kind:            kind,
		IntervalSeconds: intervalSeconds,
		Enabled:         true,
		NextRunAt:       nextRun,
		CreatedAt:       time.Now(),
	}
	f.jobs = append(f.jobs, j)
	return &j, nil
}

func (f *fakeStore) List() ([]Job, error) { return f.jobs, nil }

func (f *fakeStore) FindByID(id string) (*Job, error) {
	for i := range f.jobs {
		if f.jobs[i].ID == id {
			j := f.jobs[i]
			return &j, nil
		}
	}
	return nil, ErrNotFound
}

func (f *fakeStore) FindByKind(kind string) (*Job, error) {
	for i := range f.jobs {
		if f.jobs[i].Kind == kind {
			j := f.jobs[i]
			return &j, nil
		}
	}
	return nil, ErrNotFound
}

func (f *fakeStore) Due(now time.Time) ([]Job, error) {
	var out []Job
	for _, j := range f.jobs {
		if j.Enabled && !j.NextRunAt.After(now) {
			out = append(out, j)
		}
	}
	return out, nil
}

func (f *fakeStore) MarkRan(id string, lastRun, nextRun time.Time) error {
	f.marks++
	for i := range f.jobs {
		if f.jobs[i].ID == id {
			t := lastRun
			f.jobs[i].LastRunAt = &t
			f.jobs[i].NextRunAt = nextRun
		}
	}
	return nil
}

func (f *fakeStore) SetEnabled(id string, enabled bool) error {
	for i := range f.jobs {
		if f.jobs[i].ID == id {
			f.jobs[i].Enabled = enabled
		}
	}
	return nil
}

func (f *fakeStore) Delete(id string) error { return nil }

func (f *fakeStore) StartRun(jobID string) (*Run, error) {
	f.n++
	r := Run{ID: "run-" + string(rune('0'+f.n)), JobID: jobID, Status: "running", StartedAt: time.Now()}
	f.runs = append(f.runs, r)
	return &r, nil
}

func (f *fakeStore) FinishRun(runID, status, output, errMsg string) error {
	for i := range f.runs {
		if f.runs[i].ID == runID {
			f.runs[i].Status = status
			f.runs[i].Output = output
			f.runs[i].Error = errMsg
		}
	}
	return nil
}

func (f *fakeStore) ListRuns(jobID string, filter RunFilter, limit, offset int) ([]Run, int, error) {
	var cocok []Run
	// Simulasikan urutan terbaru dulu, seperti SQL.
	for i := len(f.runs) - 1; i >= 0; i-- {
		r := f.runs[i]
		if r.JobID != jobID {
			continue
		}
		if filter.Status != "" && r.Status != filter.Status {
			continue
		}
		if !filter.Since.IsZero() && r.StartedAt.Before(filter.Since) {
			continue
		}
		cocok = append(cocok, r)
	}
	total := len(cocok)
	if offset > total {
		offset = total
	}
	akhir := offset + limit
	if akhir > total {
		akhir = total
	}
	return cocok[offset:akhir], total, nil
}

func (f *fakeStore) Stats() (Stats, error) {
	st := Stats{Total: len(f.jobs)}
	for _, j := range f.jobs {
		if j.Enabled {
			st.Enabled++
			if st.NextDue == nil || j.NextRunAt.Before(*st.NextDue) {
				t := j.NextRunAt
				st.NextDue = &t
			}
		}
		if j.LastRunAt != nil && (st.LastRun == nil || j.LastRunAt.After(*st.LastRun)) {
			t := *j.LastRunAt
			st.LastRun = &t
		}
	}
	return st, nil
}

func (f *fakeStore) RecentRuns(limit int) ([]RunWithJob, error) {
	hasil := make([]RunWithJob, 0, limit)
	for i := len(f.runs) - 1; i >= 0 && len(hasil) < limit; i-- {
		r := f.runs[i]
		kind := ""
		for _, j := range f.jobs {
			if j.ID == r.JobID {
				kind = j.Kind
				break
			}
		}
		hasil = append(hasil, RunWithJob{Run: r, JobKind: kind})
	}
	return hasil, nil
}

func storeDenganJob(t *testing.T, kind string, nextRun time.Time) (*Service, *fakeStore, Job) {
	t.Helper()
	store := &fakeStore{}
	svc := NewService(store)
	if err := svc.Register(kind, func(ctx context.Context) (string, error) {
		return "selesai", nil
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	j, err := store.Create("uji", kind, 300, nextRun)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	return svc, store, *j
}

func TestCreateMenolakKindTakDikenal(t *testing.T) {
	svc := NewService(&fakeStore{})
	if _, err := svc.Create("uji", "tidak-ada", 300); err == nil {
		t.Fatal("mau error untuk kind tanpa handler")
	}
}

func TestCreateMenolakIntervalPendek(t *testing.T) {
	svc := NewService(&fakeStore{})
	_ = svc.Register("uji", func(ctx context.Context) (string, error) { return "", nil })
	if _, err := svc.Create("uji", "uji", 5); err == nil {
		t.Fatal("mau error untuk interval di bawah batas")
	}
}

func TestRunDueHanyaJobJatuhTempo(t *testing.T) {
	svc, store, _ := storeDenganJob(t, "uji", time.Now().Add(-time.Minute))

	n, err := svc.RunDue(context.Background())
	if err != nil {
		t.Fatalf("run due: %v", err)
	}
	if n != 1 {
		t.Errorf("job dijalankan: %d, mau 1", n)
	}
	if len(store.runs) != 1 || store.runs[0].Status != "success" {
		t.Fatalf("run tidak tercatat sukses: %+v", store.runs)
	}
	if store.runs[0].Output != "selesai" {
		t.Errorf("output: %q", store.runs[0].Output)
	}
	if store.marks != 1 {
		t.Errorf("MarkRan dipanggil %d kali, mau 1", store.marks)
	}
	if !store.jobs[0].NextRunAt.After(time.Now()) {
		t.Errorf("next run tidak maju: %v", store.jobs[0].NextRunAt)
	}
}

func TestRunDueMelewatiJobBelumJatuhTempo(t *testing.T) {
	svc, store, _ := storeDenganJob(t, "uji", time.Now().Add(time.Hour))

	n, err := svc.RunDue(context.Background())
	if err != nil {
		t.Fatalf("run due: %v", err)
	}
	if n != 0 || len(store.runs) != 0 {
		t.Errorf("tidak boleh ada run: n=%d runs=%d", n, len(store.runs))
	}
}

func TestRunDueMencatatKegagalanDanLanjut(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)
	if err := svc.Register("gagal", func(ctx context.Context) (string, error) {
		return "setengah jalan", errors.New("meledak")
	}); err != nil {
		t.Fatalf("register gagal: %v", err)
	}
	_ = svc.Register("lancar", func(ctx context.Context) (string, error) { return "oke", nil })

	if _, err := store.Create("job gagal", "gagal", 300, time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := store.Create("job lancar", "lancar", 300, time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("create: %v", err)
	}

	n, err := svc.RunDue(context.Background())
	if err != nil {
		t.Fatalf("run due: %v", err)
	}
	if n != 1 {
		t.Errorf("job sukses: %d, mau 1", n)
	}
	if len(store.runs) != 2 {
		t.Fatalf("run tercatat: %d, mau 2", len(store.runs))
	}
	var gagal bool
	for _, r := range store.runs {
		if r.Status == "failed" {
			gagal = true
			if !strings.Contains(r.Error, "meledak") {
				t.Errorf("pesan error: %q", r.Error)
			}
			if r.Output != "setengah jalan" {
				t.Errorf("output job gagal harus disimpan: %q", r.Output)
			}
		}
	}
	if !gagal {
		t.Error("kegagalan tidak tercatat")
	}
}

func TestRunNowMengabaikanJadwal(t *testing.T) {
	svc, store, j := storeDenganJob(t, "uji", time.Now().Add(time.Hour))

	run, err := svc.RunNow(context.Background(), j.ID)
	if err != nil {
		t.Fatalf("run now: %v", err)
	}
	if run.Status != "success" {
		t.Errorf("status: %s", run.Status)
	}
	if len(store.runs) != 1 {
		t.Errorf("run: %d, mau 1", len(store.runs))
	}
}

func TestEnsureDefaultIdempoten(t *testing.T) {
	svc, store, _ := storeDenganJob(t, "retensi", time.Now().Add(time.Hour))

	pertama, err := svc.EnsureDefault("Retensi", "retensi", 3600)
	if err != nil {
		t.Fatalf("ensure 1: %v", err)
	}
	kedua, err := svc.EnsureDefault("Retensi", "retensi", 3600)
	if err != nil {
		t.Fatalf("ensure 2: %v", err)
	}
	if pertama.ID != kedua.ID {
		t.Errorf("job ganda dibuat: %s vs %s", pertama.ID, kedua.ID)
	}
	if len(store.jobs) != 1 {
		t.Errorf("jumlah job: %d, mau 1", len(store.jobs))
	}
}

func TestCreateMenolakKindGanda(t *testing.T) {
	svc, _, _ := storeDenganJob(t, "retensi", time.Now().Add(time.Hour))

	if _, err := svc.Create("Retensi lain", "retensi", 3600); !errors.Is(err, ErrDuplicateKind) {
		t.Fatalf("mau ErrDuplicateKind, dapat %v", err)
	}
}

func isiRun(store *fakeStore, jobID string, jumlah int, gagalTiap int) {
	for i := 1; i <= jumlah; i++ {
		status := "success"
		if gagalTiap > 0 && i%gagalTiap == 0 {
			status = "failed"
		}
		store.runs = append(store.runs, Run{
			ID:        "run-uji-" + string(rune('a'+i)),
			JobID:     jobID,
			Status:    status,
			StartedAt: time.Now().Add(-time.Duration(jumlah-i) * time.Minute),
		})
	}
}

func TestRunsFilterStatus(t *testing.T) {
	svc, store, j := storeDenganJob(t, "uji", time.Now().Add(time.Hour))
	isiRun(store, j.ID, 6, 3) // 4 sukses, 2 gagal

	halaman, err := svc.Runs(j.ID, RunFilter{Status: "failed"}, 2, 0)
	if err != nil {
		t.Fatalf("runs: %v", err)
	}
	if halaman.Total != 2 {
		t.Errorf("total gagal: %d, mau 2", halaman.Total)
	}
	if len(halaman.Runs) != 2 {
		t.Fatalf("jumlah baris: %d, mau 2", len(halaman.Runs))
	}
	for _, r := range halaman.Runs {
		if r.Status != "failed" {
			t.Errorf("status ikut masuk: %s", r.Status)
		}
	}
}

func TestRunsPaginasi(t *testing.T) {
	svc, store, j := storeDenganJob(t, "uji", time.Now().Add(time.Hour))
	isiRun(store, j.ID, 5, 0)

	halaman, err := svc.Runs(j.ID, RunFilter{}, 2, 2)
	if err != nil {
		t.Fatalf("runs: %v", err)
	}
	if halaman.Total != 5 {
		t.Errorf("total: %d, mau 5", halaman.Total)
	}
	if len(halaman.Runs) != 2 {
		t.Errorf("baris halaman: %d, mau 2", len(halaman.Runs))
	}
	if halaman.Offset != 2 || halaman.Limit != 2 {
		t.Errorf("limit/offset: %d/%d", halaman.Limit, halaman.Offset)
	}

	// Halaman terakhir tidak boleh melebihi total.
	akhir, err := svc.Runs(j.ID, RunFilter{}, 10, 4)
	if err != nil {
		t.Fatalf("runs akhir: %v", err)
	}
	if len(akhir.Runs) != 1 {
		t.Errorf("sisa baris: %d, mau 1", len(akhir.Runs))
	}
}

func TestRunsStatusTakDikenal(t *testing.T) {
	svc, _, j := storeDenganJob(t, "uji", time.Now().Add(time.Hour))
	if _, err := svc.Runs(j.ID, RunFilter{Status: "aneh"}, 10, 0); err == nil {
		t.Fatal("mau error untuk status tak dikenal")
	}
}
