# Catatan Upgrade

Razad adalah satu binary (`razad-daemon`) dengan panel yang tertanam dan database SQLite.
Migrasi SQL ikut tertanam di binary dan dijalankan saat start selama auto-migrate aktif
(`RAZAD_AUTO_MIGRATE`, default `true`).

## v0.17.0

Menu App Center memakai katalog tetap dan helper root `install_package`.
Hanya operator yang boleh memasang; anggota lain hanya melihat katalog.
Paket dipasang lewat apt dengan nama tetap, layanan bawaan dinonaktifkan,
dan percobaan instalasi dicatat di audit.

## v0.16.37

Instance database memakai user `razad-db-<id>` sendiri; PostgreSQL/MySQL punya
socket dan inisialisasi di folder instance. Hapus instance membersihkan unit,
port nft, direktori, dan user.

## v0.16.36

Installer membuat user sistem `razad-db`; mesin database berjalan sebagai user
itu. Port database didaftarkan ke set nftables `db_ports` dan app UID diblokir.
App lama perlu restart/upload sekali agar aturan nft baru terpasang.

## v0.16.35

Redis wajib password dari `redis.conf` `0600`; `CONFIG`, `MODULE`, dan `DEBUG`
dinonaktifkan. MongoDB `--auth`; PostgreSQL SCRAM; unit database disandbox dan
dibatasi. Domain untuk `APP_URL` harus berstatus `verified`.

## v0.16.34

Database engine memakai unit helper `razad-db-*` sebagai user `razad`.
Laravel `APP_URL` memakai domain terverifikasi bila ada; restart ikut
menormalkan start command bawaan lama.

## v0.16.33

Instance database lama dirapikan saat daemon start: direktori `0700`, file
SQLite `0600`.

## v0.16.32

Laravel otomatis bind ke `127.0.0.1` memakai `${PORT:-8000}`; `APP_URL`
mengikuti port app. `npm run dev` tidak lagi dipilih otomatis. Direktori
instance database `0700` dan file SQLite `0600` (termasuk yang sudah ada).

## v0.16.31

Unit build transient kini memakai `ProtectSystem=strict`, `ProtectHome=true`,
`PrivateTmp=true`, dan `ReadWritePaths` ke sandbox; filesystem sistem read-only.

## v0.16.30

Start app menerima `PORT=<apps.port>` secara otomatis (deploy dan restart) dan
panel menampilkan port tersebut. Unit build transient kembali dibatasi
`MemoryMax=2G`, `TasksMax=512`, `CPUQuota=200%`, dan `RuntimeMaxSec`.

## v0.16.29

Clone Git kini ditulis ke `inbox/<appID>/release/<deploymentID>`; helper
membangun dari slot itu dan `StartDeployment` mengimpor ke release.

## v0.16.28

Start-up tidak lagi mengubah data root menjadi `0700`; root tetap `0711` agar
build sandbox dan app UID bisa traverse setelah restart.

## v0.16.27

Upload kini masuk ke `inbox/<appID>/source` milik daemon lalu helper
memindahkannya ke `apps/<id>/source`. Build berjalan di unit systemd transient
(`razad-build-*`) dengan `KillMode=control-group`, dan helper mematikan seluruh
cgroup sebelum menyalin artifact. Runner `local` tetap memakai alur lama.

## v0.16.26

Migrasi `0014_app_ports` memberi setiap app port loopback unik mulai 3000
(`apps.port`). Proxy hanya menerima `upstream_host=127.0.0.1` dan port milik app
dalam organisasi. Upload berulang tidak lagi memindahkan `releases/`; source
diganti per-entry dan sisa `.upload-old` dibersihkan helper.

## v0.16.20

Helper v0.16.20 harus dipasang bersama daemon. `appenv`, `logs/<id>`, dan
`releases/` sekarang milik root; app hanya memiliki isi release. Proxy apply
mensyaratkan port upstream terdaftar pada salah satu domain organisasi.
Restart memakai release `current`, bukan mengimpor ulang `apps/<id>`.

## v0.16.19

Hanya akun berstatus `active` yang bisa login atau memakai token lama. Akun
`rejected` sekarang ditolak dan seluruh sesinya dihapus. Periksa akun dengan
status selain `active` sebelum upgrade.

## v0.16.18

`RAZAD_REGISTRATION=approval` menahan akun baru sampai operator menyetujui
`GET /api/v1/admin/users` lalu `POST /api/v1/admin/users/{id}/approve`.
Throttle login per-IP dan registrasi sekarang disimpan di file JSON `0600` dan
bertahan setelah restart. Build berjalan dengan `prlimit` (2 GiB, 512 proses,
CPU-time mengikuti timeout build).

## v0.16.17

Domain baru berstatus `pending`; buat TXT `_razad.<domain>` dengan nilai
`verification_token` lalu panggil `POST /api/v1/domains/{id}/verify` sebelum
proxy apply atau SSL issue. Throttle login sekarang disimpan di
`<data>/login-throttle.json`; registrasi dibatasi 5 percobaan/IP/jam dan
`RAZAD_REGISTRATION_TOKEN` (opsional) mewajibkan field `invite`. Panel WebSocket
mengirim token lewat subprotocol, bukan query string.

## v0.16.16

Helper harus diperbarui bersama daemon. `proxy_apply`/`proxy_rollback` memakai
`/etc/nginx`, menguji wrapper sementara dengan `nginx -t`, lalu reload. Request
HTTP dari non-loopback sekarang ditolak (`426`) atau dialihkan ke HTTPS;
tambahkan reverse proxy TLS di loopback. `RAZAD_TRUSTED_NETWORKS` tetap
diizinkan untuk cleartext (misalnya QEMU 10.0.2.0/24).

## v0.16.15

Helper harus diperbarui bersama daemon. Helper memasang aturan nftables per UID
(port daemon 8080 dan rentang 8000-8999), unit app mendapat CPU/memori/tasks
limit, dan daemon merekonsiliasi status app saat start. Installer sekarang
memasang `nftables`. Tanpa socket appctl, runner tetap lokal untuk development.

## v0.16.14

### Perbaikan appctl
Socket `0660 root:razad`, unit transient di-reset sebelum start, direktori
tmp/log/env/release disiapkan, dan data root `0711` agar app user bisa mencapai
release-nya tanpa bisa membaca DB/secret. Build/migrate tetap perlu runner
privileged.

## v0.16.13

### Build/migrate terisolasi
Dengan runner privileged, build dan migrate berjalan di salinan milik app user;
hasil disalin balik ke workdir/stage. Clone/upload dan promosi masih user daemon.
Network/CPU limit belum ada.

## v0.16.12

### Helper saat instalasi
`install.sh` memasang `razad-appctl` dan socket root:razad. Runner default tetap
`local`; build/migrate belum dipindahkan ke helper.

## v0.16.11

### Jembatan workdir lama
Runner privileged mengimpor `apps/<id>` ke release milik app user sebelum start.
Build/migrate masih berjalan sebagai user daemon; ini bukan C-1 penuh.

## v0.16.10

### Privileged runner (belum default)
`RAZAD_PROCESS_RUNNER=privileged` dengan `RAZAD_APPCTL_SOCKET` memakai helper.
Pipeline deploy masih layout lama, jadi opsi ini belum boleh dipakai produksi.

## v0.16.9

### Helper root
Binary `razad-appctl` berjalan sebagai root, membuat user `razad-app-<id>`, dan
menjalankan app lewat transient unit dengan UID tersebut. Socket default
`/run/razad/appctl.sock`. Daemon belum memakai helper ini; `razad-daemon` masih
runner lama.

## v0.16.8

### Backend appctl
`Prepare`, import source, create release, snapshot appdata, dan remove sudah
memakai root tetap. Source runtime `0500`, release salinan, symlink ditolak.
Start/stop, helper binary, dan integrasi pipeline belum aktif.

## v0.16.7

### Fondasi appctl
Paket `internal/appctl` menambahkan protokol socket dengan root tetap; tidak ada
path dari daemon. Belum ada helper root, perubahan ownership, atau integrasi
upload/deploy. C-1 masih terbuka dan `RAZAD_PROCESS_RUNNER` belum menerima nilai
baru.

## v0.16.6

### Proxy per organisasi dan Git lokal
Config proxy memakai nama `<orgID>--<name>.conf`; upstream ke port daemon
ditolak. URL Git `file://` dan path lokal ditolak di produksi (test memakai opsi
internal). Validasi `nginx -t` dan reload masih menunggu helper root C-1.

## v0.16.5

### Batas input dan permission
Git URL divalidasi sama di Create/Update; upload ke app Git ditolak `409`.
Upload dibatasi `MaxBytesReader`, jumlah entri arsip, dan total hasil ekstraksi.
Database/WAL `0600`, log aplikasi `0600`, direktori data/log `0700`. AI settings
untuk organisasi personal baru tidak lagi 403 sebelum project pertama dibuat.

Belum selesai: isolasi UID aplikasi (C-1), rollback start gagal, H-3, dan jalur
undangan.

## v0.16.4

### Isolasi environment build
Build dan migrasi Laravel sekarang selalu memakai environment minimal; variabel
`RAZAD_*` tidak lagi diwarisi. Output build disensor dari token Git dan secret
daemon. Proses daemon juga di-set non-dumpable sehingga `/proc/<pid>/environ`
tidak bisa dibaca proses lain dengan UID yang sama. C-1 (app berjalan sebagai
UID daemon) masih terbuka: `secret.key` dan database tetap bisa dibaca app.

## v0.16.3

### Keamanan dan lifecycle
- Hapus aplikasi sekarang membersihkan workdir, `.prev`, staging, `.env`
  persisten, SQLite aplikasi, dan log.
- Upload arsip diekstrak ke direktori sementara; source lama baru diganti
  setelah arsip valid.
- Token Git hanya dipakai jika pemanggil lolos pemeriksaan operator.
- Notifications hanya untuk operator; pengaturan AI hanya bisa diubah admin
  organisasi.
- Process runner memakai lock per aplikasi dan status selesai per proses.
- `RAZAD_REGISTRATION` bernilai tidak dikenal (termasuk salah ketik) berarti
  registrasi tertutup; hanya `open` atau kosong yang membukanya.

## v0.16.2

### Deploy source dan race
Deploy aplikasi upload tidak lagi menghapus direktori sumber. Deploy Git
memakai staging dan hanya mengganti release setelah build selesai; clone yang
gagal meninggalkan release lama di disk. Process runner lokal sekarang memakai
mutex untuk map proses.

### Menutup registrasi
Set `RAZAD_REGISTRATION=closed` pada environment unit (misalnya
`/etc/razad/git.env`, mode `0600`) untuk menolak `POST /api/v1/auth/register`
dengan `403 registration_closed`. Akun lama tetap bisa login. Di v0.16.2 belum
ada jalur undangan atau perintah CLI untuk membuat akun baru; tutup registrasi
hanya setelah semua akun yang dibutuhkan sudah dibuat, atau buka sementara
untuk mendaftarkan mereka. Hanya nilai `open` (atau variabel kosong) yang
membuka registrasi; nilai lain, termasuk salah ketik, gagal tertutup. Default
tetap `open` sampai model kepercayaan v1 ditetapkan.

## v0.16.1

### Notifikasi Telegram
Notifications → Add a channel sekarang memilih **Telegram** secara default.
Isi nama, bot token dari @BotFather, chat ID (angka, negatif untuk grup, atau
`@channel`), dan event yang diinginkan. Token disimpan terenkripsi dan tidak
pernah dikembalikan API; yang terlihat hanya chat ID. Tombol **Send test**
mengirim pesan lewat jalur bot yang sama.

Channel webhook/Slack/Discord lama tetap berfungsi. Jika memakai API langsung,
`POST /api/v1/notifications` tanpa `kind` sekarang berarti Telegram; kirim
`kind: "webhook"` beserta `url` untuk perilaku lama.

## v0.16.0 — 2026-12-13

Tidak ada migrasi database. Tidak ada variabel lingkungan wajib baru.

### Deploy mandiri
- Tool asisten `check_deploy` memeriksa repo sebelum deploy: runtime,
  build/start, versi PHP, ekstensi, tool yang hilang, dan yang akan diunduh.
- Razad mengunduh Node.js 20 + npm (bila host tidak punya Node 18+) dan
  `composer.phar` ke `/var/lib/razad/toolchains`, dengan verifikasi checksum.
- Laravel mendapat `.env` persisten di `/var/lib/razad/appenv`, `APP_KEY`
  stabil, SQLite di `/var/lib/razad/appdata/<app>.sqlite`, dan migrasi otomatis.
- Konfirmasi deploy berjalan di latar belakang; cek status app/deployment.

### Dependency sistem
Buka Settings → System dependencies. Setiap instalasi meminta password sudo
sekali; password dikirim ke `sudo -S` lewat stdin, tidak disimpan, tidak
di-log, dan tidak dikembalikan API. Endpoint menolak password dari HTTP remote
biasa: hanya TLS, loopback, atau jaringan di `RAZAD_TRUSTED_NETWORKS`
(dipisah koma, mis. `10.0.2.0/24` untuk port-forward VM). Katalog tetap:
`php`, `php80`, `nodejs`; tidak ada nama paket dari klien.

Untuk Laravel 8, `check_deploy` mengembalikan `install_profile: php80`; deploy
memakai `/usr/bin/php8.0` bila tersedia, tanpa mengubah default host.

### Repo privat
`RAZAD_GIT_TOKEN` (scope `repo`) dibaca dari `/etc/razad/git.env` mode `0600`
(`RAZAD_GIT_TOKEN=...`), dimuat unit lewat `EnvironmentFile=`.

## v0.15.1 — 2026-12-13

Fix deploy repo privat dan start command. Tidak ada migrasi.

## v0.15.0 — 2026-12-13

Migrasi `0011_ai_org_history`. Tidak ada variabel lingkungan baru.

### Yang berubah

- **Pengaturan AI sekarang per organisasi.** Kunci dan model disimpan di
  `ai_org_settings` dan dipakai bersama anggota organisasi, bukan lagi per
  pengguna. Migrasi menyalin konfigurasi pengguna ke organisasi personalnya
  (`org-<user_id>`) bila organisasi itu ada, jadi tidak perlu memasukkan ulang
  kunci. Jika beberapa anggota punya konfigurasi berbeda, yang pertama tersalin
  yang dipakai; periksa dan simpan ulang bila perlu.
- **Riwayat percakapan disimpan** di `ai_messages` per pengguna+organisasi.
  Endpoint baru: `GET|DELETE /api/v1/ai/history`.
- **Streaming**: `POST /api/v1/ai/chat/stream` (SSE). Panel memakainya; klien
  lama di `/ai/chat` tetap berfungsi.
- **Tool baru**: `create_app`, `update_app`, `set_env`, `delete_app`,
  `list_projects`, `list_databases`, `list_domains`, `list_certificates`,
  `list_backups`.
- **Keamanan**: `run_job` kini staged dan operator-only; `list_jobs` dan
  `list_backups` juga operator-only dan tidak lagi ditawarkan ke member.
  `delete_app` staged. `create_app`/`update_app`/`set_env` langsung jalan dan
  tetap memakai pemeriksaan ownership/organisasi.

## v0.14.0 — 2026-12-13

Tidak ada migrasi database.

### Cara update mulai versi ini

Instalasi v0.14.0 menulis `/etc/sudoers.d/razad-update`, sehingga panel bisa
memperbarui dirinya. Untuk instalasi lama, jalankan installer sekali lagi agar
unit, config, dan aturan sudo ikut diperbarui, lalu:

```sh
sudo razad-daemon -update              # rilis terbaru
sudo razad-daemon -update-version v0.14.1
sudo razad-daemon -update -update-no-restart   # pasang saja, restart manual
```

Panel: Settings → Updates (hanya operator). Tombol *Update now* memanggil
perintah yang sama dan me-restart service; sesi login tetap ada karena data
tidak berubah. Binary lama disimpan sebagai `/usr/local/bin/razad-daemon.prev`.

### Perubahan config

- Config YAML sekarang benar-benar dibaca lewat `RAZAD_CONFIG`
  (`/etc/razad/razad.yaml`). Sebelumnya file ini diabaikan, jadi `host`,
  `port`, dan `data_dir` di dalamnya tidak berpengaruh.
- File config dimiliki `root:razad` mode `0640`.
- `secret_key` kosong tidak lagi menggagalkan start; kunci dibuat di
  `<data>/secret.key` (`0600`) dan tidak pernah dirotasi otomatis.

### Rollback

Pasang kembali binary lama dari `razad-daemon.prev` atau rilis sebelumnya, lalu
`sudo systemctl restart razad`. Data tetap kompatibel.

## v0.13.0 — 2026-12-12

Migrasi `0010_security_scope`. Tidak ada variabel lingkungan baru yang wajib;
`RAZAD_OPERATOR_EMAILS` dan `RAZAD_ADMIN_PASSWORD` opsional.

### Yang berubah dan perlu tindakan

- **Semua sesi lama berakhir.** Tabel `sessions` dibangun ulang untuk menyimpan
  digest token, bukan token aslinya. Setiap pengguna masuk sekali lagi.
- **Backup, Jobs, feed log semua aplikasi, dan wildcard audit kini hanya untuk
  operator.** Akun `admin@razad.local` otomatis operator. Untuk akun lain, isi
  `RAZAD_OPERATOR_EMAILS=email1,email2` atau jalankan
  `UPDATE users SET is_operator = 1 WHERE email = '...';`.
- **Sandi admin awal tidak lagi `razadadmin`.** Setel `RAZAD_ADMIN_PASSWORD`
  sebelum start pertama, atau baca sandi acak di
  `<data>/initial-admin-password.txt` (0600) lalu hapus file itu setelah masuk.
- **Domain dan sertifikat kini terikat organisasi.** Baris sertifikat lama
  diisi `organization_id` dari domainnya oleh migrasi. Jika ada domain lama
  tanpa organisasi, perbaiki barisnya sebelum memakai halaman SSL.
- **Webhook dan base URL AI harus host publik.** Loopback/private ditolak;
  Ollama di localhost tetap diizinkan. Untuk endpoint internal lain, set
  `RAZAD_ALLOW_PRIVATE_EGRESS=1` secara sadar.
- **Aplikasi tidak lagi mewarisi environment daemon** (`RAZAD_*`). Jika start
  command diam-diam bergantung pada variabel itu, pindahkan ke Environment
  Variables aplikasi.
- **Batas 20 instance database per pemilik.** Hapus instance lama bila perlu.
- **Body JSON dibatasi 1 MiB**; unggahan arsip tetap sampai 100 MiB.

### Rollback

Pasang binary v0.12.0 dan turunkan migrasi (`-migrate-down`). Sesi, flag
operator, kepemilikan sertifikat, dan kolom audit akan hilang; data lain tidak
berubah.

## v0.12.0 — 2026-12-12

Tidak ada migrasi dan tidak ada variabel lingkungan baru.

### Yang berubah

- Metrik per app: `GET /api/v1/apps/{id}/metrics` mengembalikan CPU (%), memori (byte dan bentuk
  terbaca), jumlah proses, pid, dan waktu sampel. Halaman app menampilkan kartu **Live usage** dan
  memperbaruinya tiap lima detik.
- Angka dijumlahkan untuk seluruh process group, bukan hanya proses pemimpin, jadi pembungkus seperti
  `npm start` tidak menyembunyikan CPU/memori server sebenarnya.
- App milik pengguna lain tetap `404`; app yang berhenti menjawab `available: false` dengan
  `reason: "not running"`, bukan error.
- Runner proses mendapat metode `PID`: runner lokal membaca file pid, runner systemd membaca
  `MainPID` dari `systemctl show`.
- Teks dashboard yang menyesatkan ("AI monitoring coming soon", "Log streaming coming in Phase 7")
  diganti dengan keterangan yang sesuai dengan fitur yang sudah ada.

### Rollback

Pasang binary v0.11.0 seperti biasa. Tidak ada perubahan skema.

## v0.11.0 — 2026-12-12

Tidak ada migrasi dan tidak ada variabel lingkungan baru.

### Yang berubah

- Aksi berisiko dari asisten (`deploy_app`, `restart_app`, `stop_app`) tidak lagi dijalankan saat model
  berpikir. Panel menampilkan kartu **Approval needed**; aksi baru berjalan setelah **Confirm**.
- Endpoint baru: `POST /api/v1/ai/actions/{id}/confirm` dan `POST /api/v1/ai/actions/{id}/cancel`.
- Aksi berlaku lima menit, hanya untuk pengguna yang memintanya, dan hanya bisa dipakai sekali
  (`404 action_not_found` pada percobaan kedua). Satu pengguna hanya boleh punya satu aksi menunggu;
  panggilan berisiko berikutnya dijawab `409 action_pending`.
- Konfirmasi menjalankan tool yang sama dengan identitas pemanggil, jadi kepemilikan app dan kebijakan
  organisasi tetap berlaku; kegagalan dijawab `422 action_failed`.
- Keputusan dicatat sebagai `ai.action.confirm` / `ai.action.cancel`.

### Rollback

Pasang binary v0.10.0 seperti biasa. Tidak ada perubahan skema.

## v0.10.0 — 2026-12-12

Tidak ada migrasi dan tidak ada variabel lingkungan baru.

### Yang berubah

- Sertifikat SSL bisa dihapus dari tab Domains → SSL, atau lewat
  `DELETE /api/v1/ssl/certificates/{id}`.
- Penghapusan menghapus record dan salinan lokal Razad (`<data>/live/<domain>`). Sertifikat **tidak**
  dicabut di CA dan direktori certbot tidak disentuh.
- Hanya admin organisasi aktif yang boleh menghapus (`403` untuk member, `400 missing_org` tanpa
  organisasi aktif), karena tabel sertifikat belum memiliki kolom pemilik.
- Sertifikat berstatus `issuing`/`renewing` tidak bisa dihapus (`409 in_progress`).
- Penghapusan dicatat sebagai `ssl.delete`.

### Rollback

Pasang binary v0.9.0 seperti biasa. Tidak ada perubahan skema.

## v0.9.0 — 2026-12-12

Tidak ada migrasi dan tidak ada variabel lingkungan baru.

### Yang berubah

- Halaman **Organization** (`/organization`) untuk melihat anggota, menambah akun yang sudah ada
  lewat email, mengubah role (admin/member), dan mengeluarkan anggota. Pemilik organisasi tidak
  bisa dikeluarkan atau diturunkan.
- Endpoint baru: `GET|POST /api/v1/orgs/{id}/members`, `PATCH|DELETE /api/v1/orgs/{id}/members/{userID}`.
  Hanya admin yang boleh mengubah; anggota lain hanya bisa membaca; bukan anggota mendapat `404`.
- `GET /api/v1/orgs` kini menyertakan `role` dan `owner_user_id` (tambahan, tidak memutus klien lama).
- Registrasi menyimpan `name` yang dikirim. Sebelumnya nama selalu ditimpa dengan email, jadi akun
  yang dibuat dari panel bernama sama dengan emailnya.
- Perubahan anggota dicatat sebagai `org.member.add`, `org.member.role`, `org.member.remove`.

### Rollback

Pasang binary v0.8.0 seperti biasa. Tidak ada perubahan skema.

## v0.8.0 — 2026-12-12

Tidak ada migrasi dan tidak ada variabel lingkungan baru.

### Yang berubah

- Password dan connection string database bisa dilihat dari panel lewat tombol **Show password**
  pada kartu instance. Endpoint: `GET /api/v1/databases/{id}/credentials`.
- Setiap pembukaan kredensial dicatat di audit sebagai `database.reveal_credentials`; pembuatan
  database tidak dihitung sebagai reveal.
- Respons kredensial memakai `Cache-Control: no-store`, dan daftar database tetap tidak memuat
  password.
- Respons `POST /api/v1/databases` berbentuk `{instance, initial_credentials}`; panel kini membaca
  bentuk itu dengan benar, sehingga database yang baru dibuat tidak lagi tampil kosong.

### Rollback

Pasang binary v0.7.1 seperti biasa. Tidak ada perubahan skema.

## v0.7.1 — 2026-12-12

Rilis perbaikan: v0.7.0 tidak mendaftarkan route `PATCH /api/v1/apps/{id}`, jadi form Edit di panel
menjawab `405`. Tidak ada perubahan skema maupun variabel lingkungan; cukup ganti binary.

## v0.7.0 — 2026-12-12

Tidak ada migrasi dan tidak ada variabel lingkungan baru.

### Yang berubah

- Aplikasi bisa diedit dari halaman detail: nama, Git URL, runtime, dan start command
  (`PATCH /api/v1/apps/{id}`). Perubahan berlaku pada deploy atau restart berikutnya — proses yang
  sedang berjalan tidak di-restart otomatis.
- Slug aplikasi tidak berubah saat nama diedit, supaya direktori deploy dan URL lama tetap valid.
- Runtime yang tidak dikenal ditolak `400 validation_error`; Git URL harus diawali `http://`,
  `https://`, `ssh://`, atau `git@`, dan nilai kosong menghapus tautan repo.
- Edit aplikasi milik akun lain menjawab `404 not_found`.
- Setiap perubahan dicatat sebagai `app.update` beserta field yang berubah.

### Rollback

Pasang binary v0.6.0 seperti biasa. Kolom yang berubah memakai skema yang sama, jadi tidak ada
langkah database.

## v0.6.0 — 2026-12-12

Tidak ada migrasi baru dan tidak ada variabel lingkungan baru.

### Yang berubah

- Halaman **Projects** tersedia di sidebar: buat, ubah, dan hapus project, lengkap dengan jumlah app.
  Form aplikasi kini memilih project, dan daftar aplikasi menampilkan kolom project.
- Project yang masih berisi app tidak bisa dihapus (`409 project_not_empty`). Pindahkan atau hapus
  app-nya dulu — ini mencegah app yatim, karena tabel `apps` mereferensikan `projects(id)` tanpa
  cascade.
- Akun baru otomatis mendapat workspace pribadi (`Personal Workspace` + `Default Project`) saat
  pertama kali membuka Projects, tanpa perlu deploy app lebih dulu.
- `GET /api/v1/projects` menyertakan `app_count`.

### Rollback

Pasang binary v0.5.2 seperti biasa. Project yang dibuat di v0.6.0 tetap ada di database dan tetap
terbaca oleh v0.5.2; keduanya memakai skema yang sama.

## v0.5.2 — 2026-12-12

Perbaikan kecil pada daftar sesi: dua login dalam detik yang sama bisa tampil dengan
urutan acak sehingga sesi yang ditandai "this session" salah. Tidak ada migrasi dan
tidak ada variabel lingkungan baru; cukup pasang binary baru.

## v0.5.1 — 2026-12-12

Tidak ada perubahan skema dan tidak ada variabel lingkungan baru. Rilis ini menambah
pipeline otomatis dan aset arm64.

### Yang perlu diketahui

- Aset rilis kini dibuat oleh GitHub Actions dari tag. Menjalankan ulang untuk tag yang sama:
  `gh workflow run release.yml -f tag=vX.Y.Z`, lalu `gh run watch <id>`.
- Unduhan `linux/arm64` tersedia (`razad-daemon_…_linux_arm64.tar.gz` dan
  `razad-daemon-linux-arm64`); `SHA256SUMS` kini mencakup kedua arsitektur.
- `web/package-lock.json` ikut di-track; `npm ci` sekarang reproducible di checkout bersih.
- Rollback: pasang binary v0.5.0 seperti biasa; tidak ada migrasi yang perlu dibatalkan.

## v0.5.0 — 2026-12-12

Razad Assistant menjadi fitur nyata: preset provider populer, kunci API disimpan
terenkripsi, dan asisten bisa membaca app/log/deployment/job lalu menjalankan
deploy, restart, stop, atau job atas permintaan pengguna. Tidak ada variabel
lingkungan baru.

### Langkah upgrade

1. Hentikan layanan, backup, pasang binary baru, nyalakan lagi.
2. Migrasi `0009_ai_settings` berjalan otomatis (satu tabel baru).

### Yang perlu diketahui

- Kunci API dienkripsi dengan `RAZAD_SECRET_KEY`. **Jangan mengganti kunci itu** setelah
  menyimpan kunci provider: nilai lama menjadi tidak terbaca dan pengguna harus menempel
  ulang kuncinya. Kunci tidak pernah dikembalikan API; UI hanya menampilkan "stored".
- Daemon memanggil provider langsung dari host-nya. Tanpa egress HTTPS ke
  `api.openai.com`, `api.anthropic.com`, dan seterusnya, Test connection akan gagal.
  Ollama lokal cukup `http://127.0.0.1:11434/v1` tanpa kunci.
- Tool asisten memakai identitas pengguna yang sedang login, jadi kebijakan organisasi
  (`deploy_disabled`, `max_running_apps`, `allowed_runtimes`) tetap berlaku dan penolakan
  muncul sebagai `403 policy_denied` di dalam jawaban asisten.
- Endpoint lama `POST /api/v1/ai/actions` dihapus; permintaan ke sana sekarang 404.
- Rollback: pasang binary v0.4.0; tabel `ai_settings` tidak mengganggu. Untuk membuangnya:
  `razad-daemon -migrate-down 1`.

## v0.4.0 — 2026-12-12

Kebijakan kini bisa diubah per organisasi dari halaman Policies. Tidak ada variabel
lingkungan baru.

### Langkah upgrade

1. Hentikan layanan, backup, pasang binary baru, nyalakan lagi.
2. Migrasi `0008_policy_overrides` berjalan otomatis dan hanya menambah satu tabel; untuk
   manual: `razad-daemon -migrate-status` lalu `-migrate`.

### Yang berubah dan perlu diketahui

- Tiga kebijakan bisa diubah per organisasi: `deploy_disabled` (jeda semua deploy),
  `max_running_apps` (batas app berjalan, 0 = tanpa batas), dan `allowed_runtimes`
  (hanya runtime terdeteksi tertentu). Endpoint: `PUT/PATCH /api/v1/policies/{key}`,
  `DELETE /api/v1/policies/{key}`; perubahan tercatat di audit sebagai `policy.update`
  dan `policy.reset`.
- Penolakan berbentuk `403 policy_denied` dengan alasan, berlaku untuk deploy, restart,
  redeploy, dan rollback. Runtime yang tidak bisa dideteksi (`unknown`) tidak diblokir
  oleh allowlist — menebak hanya akan memblokir deploy yang sah.
- Kebijakan per organisasi berlaku untuk semua anggotanya; tidak ada tahap persetujuan.
- Rollback: pasang binary v0.3.0; tabel `policy_overrides` tidak mengganggu. Untuk
  membuang tabelnya: `razad-daemon -migrate-down 1`.

## v0.3.0 — 2026-12-12

Tiga halaman yang tadinya kosong kini berisi data nyata: Events, Services, dan Policies.
Tidak ada migrasi dan tidak ada variabel lingkungan baru.

### Langkah upgrade

1. Hentikan layanan, backup seperti biasa, pasang binary baru, lalu nyalakan lagi.
2. Tidak perlu menjalankan migrasi; skema tetap di `0007`.

### Yang perlu diketahui

- **Events** menggabungkan aksi audit (hanya milik pengguna yang meminta), deployment pada app
  yang bisa dilihat pemanggil, dan run job latar. Run job bersifat daemon-wide karena jadwal job
  memang tidak dimiliki satu organisasi — jangan anggap baris `job` sebagai data per-tenant.
- **Services** adalah monitor untuk worker internal daemon: scheduler, log tailer, hub WebSocket,
  dan pengiriman notifikasi. Ini bukan pengelola Redis/queue; proses aplikasi ada di Applications.
- **Policies** hanya-baca. Nilai bertanda `config` diubah lewat konfigurasi/environment lalu
  restart; nilai `built-in` adalah konstanta kode.

## v0.2.0 — 2026-12-12

Halaman Settings berisi data nyata: profil, organisasi, ganti kata sandi, daftar sesi per
perangkat, dan kartu Node yang hanya-baca. Tidak ada variabel lingkungan baru.

### Langkah upgrade

1. Hentikan layanan: `sudo systemctl stop razad`.
2. Backup seperti biasa (`VACUUM INTO`, lihat bagian v0.1.0).
3. Pasang binary baru (`make build` lalu `install -m 0755 build/razad-daemon /usr/local/bin/`).
4. Migrasi `0007_session_context` berjalan otomatis pada start pertama: menambah kolom
   `ip` dan `user_agent` pada tabel `sessions`. Untuk manual: `razad-daemon -migrate-status`
   lalu `-migrate`.
5. Nyalakan lagi dan buka **Settings**.

### Yang berubah

- Sesi yang dibuat **sebelum** upgrade tidak punya alamat/perangkat tercatat; panel
  menampilkannya sebagai `Unknown client` / `unknown address`. Sesi baru tercatat lengkap.
- Mengganti kata sandi mengeluarkan **semua sesi lain**, sesi yang mengganti tetap hidup.
  Sesi sendiri tidak bisa dicabut dari daftar (tombolnya tidak muncul; API menjawab
  `400 current_session`) — gunakan Sign out.
- Email tidak dapat diubah dari Settings; itu identitas login dan butuh verifikasi ulang.
- Kolom `sessions.token` tetap disimpan apa adanya seperti sebelumnya. Kalau nanti ingin
  token di-hash, itu migrasi tersendiri.

### Rollback

- Binary: pasang kembali binary v0.1.0. Kolom baru tidak mengganggu binary lama.
- Migrasi turun: `razad-daemon -migrate-down 1` menghapus kolom `ip`/`user_agent` dan index
  `idx_sessions_user_id`.

## v0.1.0 — 2026-12-12

Rilis bertag pertama. Isinya: scheduler job latar, backup/restore, kanal notifikasi,
pemeriksaan kapasitas disk, halaman Deployments + Audit Log, halaman detail aplikasi dengan
log langsung, penyempitan akses per organisasi, dan perbaikan siklus hidup proses aplikasi.

### Langkah upgrade dari build pra-rilis

1. Catat versi yang berjalan. Build pra-rilis menolak flag `-version`; itu sendiri tanda
   bahwa binary masih sebelum rilis ini.
2. Hentikan layanan: `sudo systemctl stop razad`.
3. Ambil backup database sebelum menyentuh apa pun:

   ```bash
   sqlite3 /var/lib/razad/razad.db "VACUUM INTO '/var/backups/razad-pre-0.1.0.db'"
   ```

   (`VACUUM INTO` aman dipakai saat daemon berhenti; jangan menyalin file `.db` mentah
   selagi proses masih menulis.)
4. Bangun dan pasang binary baru — panel harus dibangun lebih dulu karena ikut tertanam:

   ```bash
   make build                     # web/build lalu build/razad-daemon
   sudo install -m 0755 build/razad-daemon /usr/local/bin/razad-daemon
   ```

5. Migrasi `0004_jobs`, `0005_backups`, dan `0006_notifications` berjalan otomatis pada
   start pertama. Untuk kontrol manual, lihat status dan terapkan sendiri:

   ```bash
   razad-daemon -migrate-status
   razad-daemon -migrate
   ```

6. Nyalakan lagi dan periksa log awal:

   ```bash
   sudo systemctl start razad
   journalctl -u razad -n 50 --no-pager
   ```

### Variabel lingkungan baru

| Variabel | Default | Catatan |
| --- | --- | --- |
| `RAZAD_DISK_WARN_PERCENT` | `80` | Ambang peringatan kapasitas; wajib lebih kecil dari ambang kritis. |
| `RAZAD_DISK_CRIT_PERCENT` | `90` | Ambang kritis kapasitas. |
| `RAZAD_ALLOWED_ORIGINS` | kosong | Origin tambahan untuk WebSocket, dipisah koma, mis. `http://localhost:5173`. |

`RAZAD_SECRET_KEY` (64 karakter hex) tetap wajib dan **jangan diganti** pada data yang sudah
ada: kunci itu membuka variabel environment aplikasi, kredensial database, dan URL kanal
notifikasi yang tersimpan.

### Perubahan perilaku yang perlu diperhatikan

- **Login dibatasi:** lima kata sandi salah untuk satu alamat klien + email dalam lima menit
  dijawab `429` dengan `Retry-After`. Skrip yang menembak login berulang harus menghormati
  header itu; restart daemon mengosongkan hitungan.
- **WebSocket menolak origin asing:** host dan skema harus sama dengan permintaan, atau
  origin-nya didaftarkan di `RAZAD_ALLOWED_ORIGINS`. Klien tanpa header `Origin` tetap boleh.
- **Token di query string hanya untuk `/ws`.** Rute REST wajib memakai header
  `Authorization: Bearer …`; `?token=` dijawab `401`.
- **Satu jadwal per jenis job.** Membuat job kedua untuk jenis yang sama dijawab
  `409 job_exists`, bukan error indeks database.
- **Restore hanya lewat CLI** (`razad-daemon -restore <file>`) dan daemon harus mati.
  Database lama disalin ke `razad.db.pre-restore-<stamp>` sebelum ditimpa.
- **Rollback deployment benar-benar menjalankan pipeline** (batas 15 menit) memakai baris
  deployment yang sama; baris `pending` tanpa proses adalah bug, bukan keadaan normal.
- **Proses aplikasi dilepas dari request HTTP** yang memulainya, dan berjalan di process
  group sendiri. Sebelumnya restart bisa mencatat `process started` lalu langsung
  `process exited … signal: killed`, dan anak `node` sempat bertahan memegang port.
- **Peringatan disk hanya saat level berubah**, bukan setiap jam.
- **Backup** memakai `VACUUM INTO`, disimpan `0600`, dan tujuh arsip terbaru dipertahankan.

### Verifikasi setelah upgrade

```bash
razad-daemon -version                 # razad-daemon v0.1.0
curl -s localhost:8080/api/v1/health
```

Di panel, minimal periksa: login berhasil; Applications → detail app menampilkan ekor log
(halaman tidak kosong walau proses sudah lama berjalan); Jobs → Run now menambah satu baris
riwayat; Backups → ambil backup database lalu unduh; Deployments → rollback satu baris
`success` berubah menjadi `running` lalu `success`.

### Rollback ke versi sebelumnya

- Binary: pasang kembali binary lama. Tabel baru tidak mengganggu binary lama, tetapi
  jangan menjalankan job/backup dari binary lama setelah migrasi 0004–0006 diterapkan.
- Data: hentikan daemon, lalu `razad-daemon -restore <arsip.db|arsip.tar.gz>`.
- Migrasi turun: `razad-daemon -migrate-down 1` menghapus satu migrasi terakhir
  (tabel `notification_channels`) — hanya lakukan bila memang membuang data tersebut.
