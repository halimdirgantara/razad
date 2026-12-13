<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
	import { api } from '$lib/api/client';
	import { currentUser } from '$lib/stores/auth';
	import { onMount } from 'svelte';

	type User = { id: string; name: string; email: string };
	type Membership = { id: string; name: string; slug: string; role: string };
	type SessionInfo = {
		id: string;
		created_at: string;
		expires_at: string;
		ip: string;
		user_agent: string;
		current: boolean;
	};
	type UpdateInfo = {
		current: string;
		latest: string;
		available: boolean;
		url?: string;
		notes?: string;
		updating: boolean;
	};
	type Dependency = { id: string; label: string; description: string; installed: boolean };
	type DependencyStatus = {
		running: boolean;
		profile_id?: string;
		state: string;
		log?: string;
		error?: string;
	};
	type SystemInfo = {
		version: string;
		mode: string;
		go_version: string;
		os: string;
		arch: string;
		uptime_seconds: number;
		port: number;
		data_dir: string;
		db_path: string;
		process_runner: string;
		session_ttl_minutes: number;
		disk_warn_percent: number;
		disk_crit_percent: number;
	};

	let user = $state<User | null>(null);
	let organisasi = $state<Membership[]>([]);
	let sesi = $state<SessionInfo[]>([]);
	let info = $state<SystemInfo | null>(null);
	let updateInfo = $state<UpdateInfo | null>(null);
	let updateBusy = $state(false);
	let updateMessage = $state('');
	let deps = $state<Dependency[]>([]);
	let depStatus = $state<DependencyStatus | null>(null);
	let depPilih = $state<Dependency | null>(null);
	let depPassword = $state('');
	let depBusy = $state(false);
	let depError = $state('');
	let memuat = $state(true);
	let error = $state('');
	let sukses = $state('');

	let nama = $state('');
	let menyimpanNama = $state(false);

	let sandiLama = $state('');
	let sandiBaru = $state('');
	let sandiUlang = $state('');
	let menyimpanSandi = $state(false);

	function waktu(iso: string) {
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return '—';
		return d.toLocaleString('en-GB', {
			day: '2-digit',
			month: 'short',
			year: 'numeric',
			hour: '2-digit',
			minute: '2-digit'
		});
	}

	function durasi(detik: number) {
		if (detik <= 0) return '—';
		const hari = Math.floor(detik / 86400);
		const jam = Math.floor((detik % 86400) / 3600);
		const menit = Math.floor((detik % 3600) / 60);
		if (hari > 0) return `${hari}d ${jam}h`;
		if (jam > 0) return `${jam}h ${menit}m`;
		return `${menit}m`;
	}

	// Label perangkat dibuat sederhana dan jujur: ambil nama klien yang dikenal,
	// sisanya tampilkan apa adanya (dipotong).
	function perangkat(agent: string) {
		if (!agent) return 'Unknown client';
		const dikenal: Array<[RegExp, string]> = [
			[/Firefox\/(\d+)/, 'Firefox'],
			[/Edg\/(\d+)/, 'Edge'],
			[/OPR\/(\d+)/, 'Opera'],
			[/Chrome\/(\d+)/, 'Chrome'],
			[/Version\/[\d.]+.*Safari/, 'Safari'],
			[/curl\//, 'curl'],
			[/Go-http-client/, 'Go client']
		];
		for (const [pola, namaKlien] of dikenal) {
			if (pola.test(agent)) {
				return agent.includes('Mobile') ? `${namaKlien} (mobile)` : namaKlien;
			}
		}
		return agent.slice(0, 40);
	}

	async function muatDeps() {
		if (!$currentUser?.is_operator) return;
		const res = await api.get<{ dependencies: Dependency[] }>('/system/dependencies');
		if (res.data) deps = res.data.dependencies ?? [];
		const st = await api.get<DependencyStatus>('/system/dependencies/status');
		if (st.data) {
			depStatus = st.data;
			if (st.data.running) void pantauDep();
		}
	}

	function pilihDep(d: Dependency) {
		depPilih = d;
		depPassword = '';
		depError = '';
	}

	async function pasangDep() {
		if (!depPilih || !depPassword) return;
		depBusy = true;
		depError = '';
		const res = await api.post<DependencyStatus>('/system/dependencies/install', {
			profile_id: depPilih.id,
			password: depPassword
		});
		depPassword = '';
		if (res.error) {
			depError = res.error.message;
			depBusy = false;
			return;
		}
		if (res.data) depStatus = res.data;
		void pantauDep();
	}

	async function pantauDep() {
		for (let i = 0; i < 600; i++) {
			await new Promise((r) => setTimeout(r, 2000));
			const res = await api.get<DependencyStatus>('/system/dependencies/status');
			if (res.data) depStatus = res.data;
			if (!depStatus?.running) {
				depBusy = false;
				depPilih = depStatus?.state === 'success' ? null : depPilih;
				await muatDeps();
				return;
			}
		}
		depBusy = false;
		depError = 'The installer is still running; reload this page to see the result.';
	}

	async function muat() {
		try {
			const [p, s, i] = await Promise.all([
				api.get<{ user: User; organizations: Membership[] }>('/settings/profile'),
				api.get<{ sessions: SessionInfo[] }>('/settings/sessions'),
				api.get<SystemInfo>('/system/info')
			]);
			if (p.data) {
				user = p.data.user;
				organisasi = p.data.organizations ?? [];
				nama = p.data.user.name;
			} else {
				error = p.error?.message ?? 'Cannot read the profile';
			}
			if (s.data) sesi = s.data.sessions ?? [];
			if (i.data) info = i.data;
			void muatUpdate();
			void muatDeps();
		} catch {
			error = 'Cannot reach the daemon';
		} finally {
			memuat = false;
		}
	}

	async function muatUpdate() {
		try {
			const res = await api.get<UpdateInfo>('/system/update');
			if (res.data) updateInfo = res.data;
		} catch {
			// Members get 403; the card simply stays hidden.
		}
	}

	async function terapkanUpdate() {
		updateBusy = true;
		updateMessage = '';
		try {
			const res = await api.post<{ status: string; version: string }>('/system/update');
			if (res.error) {
				updateMessage = res.error.message;
				return;
			}
			const target = res.data?.version ?? updateInfo?.latest ?? '';
			updateMessage = `Memasang ${target}…`;
			for (let i = 0; i < 60; i++) {
				await new Promise((r) => setTimeout(r, 2000));
				const check = await api.get<SystemInfo>('/system/info').catch(() => null);
				if (check?.data && check.data.version === target) {
					location.reload();
					return;
				}
			}
			updateMessage = 'Pembaruan masih berjalan. Muat ulang halaman ini beberapa saat lagi.';
		} catch {
			updateMessage = 'Pembaruan gagal dimulai.';
		} finally {
			updateBusy = false;
		}
	}

	async function simpanNama() {
		menyimpanNama = true;
		error = '';
		sukses = '';
		try {
			const res = await api.patch<{ user: User }>('/settings/profile', { name: nama });
			if (res.error) {
				error = res.error.message;
				return;
			}
			if (res.data) {
				user = res.data.user;
				nama = res.data.user.name;
			}
			sukses = 'Display name saved.';
		} finally {
			menyimpanNama = false;
		}
	}

	async function gantiSandi() {
		error = '';
		sukses = '';
		if (sandiBaru !== sandiUlang) {
			error = 'The new passwords do not match.';
			return;
		}
		if (sandiBaru.length < 8) {
			error = 'The new password must be at least 8 characters.';
			return;
		}
		menyimpanSandi = true;
		try {
			const res = await api.post('/settings/password', {
				current_password: sandiLama,
				new_password: sandiBaru
			});
			if (res.error) {
				error =
					res.error.code === 'wrong_password'
						? 'The current password is wrong.'
						: res.error.code === 'weak_password'
							? 'Use a different password of at least 8 characters.'
							: res.error.message;
				return;
			}
			sandiLama = '';
			sandiBaru = '';
			sandiUlang = '';
			sukses = 'Password changed. Every other session was signed out.';
			const s = await api.get<{ sessions: SessionInfo[] }>('/settings/sessions');
			if (s.data) sesi = s.data.sessions ?? [];
		} finally {
			menyimpanSandi = false;
		}
	}

	async function cabutSesi(id: string) {
		if (!confirm('Sign this session out?')) return;
		error = '';
		sukses = '';
		const res = await api.delete(`/settings/sessions/${encodeURIComponent(id)}`);
		if (res.error) {
			error = res.error.message;
			return;
		}
		sesi = sesi.filter((s) => s.id !== id);
		sukses = 'Session signed out.';
	}

	async function cabutSesiLain() {
		if (!confirm('Sign out every other session?')) return;
		error = '';
		sukses = '';
		const res = await api.delete<{ revoked: number }>('/settings/sessions');
		if (res.error) {
			error = res.error.message;
			return;
		}
		const jumlah = res.data?.revoked ?? 0;
		sukses =
			jumlah === 0
				? 'No other sessions were open.'
				: `${jumlah} other session${jumlah === 1 ? '' : 's'} signed out.`;
		sesi = sesi.filter((s) => s.current);
	}

	onMount(muat);
</script>

<svelte:head><title>Settings — Razad</title></svelte:head>

<h1>Settings</h1>
<p class="text-muted meta pendahuluan">
	Your account, the sessions attached to it, and how this daemon was started.
</p>

{#if error}
	<div class="banner error">{error}</div>
{/if}
{#if sukses}
	<div class="banner success">{sukses}</div>
{/if}

{#if memuat}
	<p class="text-muted">Loading…</p>
{:else}
	<div class="grid">
		<Card title="Profile">
			{#if user}
				<p class="email">{user.email}</p>
				<form
					class="baris"
					onsubmit={(e) => {
						e.preventDefault();
						simpanNama();
					}}
				>
					<label for="nama">Display name</label>
					<input id="nama" bind:value={nama} maxlength="80" />
					<Button type="submit" variant="secondary" size="sm" disabled={menyimpanNama || !nama.trim()}>
						{menyimpanNama ? 'Saving…' : 'Save'}
					</Button>
				</form>
				<p class="text-muted meta">The email is the login identifier and cannot be changed here.</p>
			{/if}
		</Card>

		<Card title="Organizations">
			{#if organisasi.length === 0}
				<p class="text-muted meta">No organization yet.</p>
			{:else}
				<ul class="daftar">
					{#each organisasi as o (o.id)}
						<li>
							<div>
								<strong>{o.name}</strong>
								<span class="text-muted meta"> /{o.slug}</span>
							</div>
							<span class="chip">{o.role}</span>
						</li>
					{/each}
				</ul>
			{/if}
		</Card>

		<Card title="Password">
			<form
				class="form-sandi"
				onsubmit={(e) => {
					e.preventDefault();
					gantiSandi();
				}}
			>
				<label for="lama">Current password</label>
				<input id="lama" type="password" autocomplete="current-password" bind:value={sandiLama} />
				<label for="baru">New password</label>
				<input id="baru" type="password" autocomplete="new-password" bind:value={sandiBaru} />
				<label for="ulang">Repeat new password</label>
				<input id="ulang" type="password" autocomplete="new-password" bind:value={sandiUlang} />
				<div>
					<Button
						type="submit"
						variant="primary"
						size="sm"
						disabled={menyimpanSandi || !sandiLama || !sandiBaru || !sandiUlang}
					>
						{menyimpanSandi ? 'Changing…' : 'Change password'}
					</Button>
				</div>
			</form>
			<p class="text-muted meta">Changing the password signs out every other session.</p>
		</Card>

		<Card title="Sessions">
			{#snippet actions()}
				<Button variant="ghost" size="sm" onclick={cabutSesiLain} disabled={sesi.length <= 1}>
					Sign out others
				</Button>
			{/snippet}
			{#if sesi.length === 0}
				<p class="text-muted meta">No session recorded.</p>
			{:else}
				<ul class="daftar sesi">
					{#each sesi as s (s.id)}
						<li>
							<div class="sesi-info">
								<div>
									<strong>{perangkat(s.user_agent)}</strong>
									{#if s.current}<span class="chip current">this session</span>{/if}
								</div>
								<span class="text-muted meta">
									{s.ip || 'unknown address'} · opened {waktu(s.created_at)} · expires {waktu(s.expires_at)}
								</span>
							</div>
							{#if !s.current}
								<Button variant="ghost" size="sm" onclick={() => cabutSesi(s.id)}>Sign out</Button>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</Card>

		<Card title="Node">
			{#if info}
				<dl class="info dua">
					<div><dt>Version</dt><dd>{info.version}</dd></div>
					<div><dt>Mode</dt><dd>{info.mode}</dd></div>
					<div><dt>Go</dt><dd>{info.go_version}</dd></div>
					<div><dt>Platform</dt><dd>{info.os}/{info.arch}</dd></div>
					<div><dt>Uptime</dt><dd>{durasi(info.uptime_seconds)}</dd></div>
					<div><dt>Listen port</dt><dd>{info.port}</dd></div>
					<div><dt>Data directory</dt><dd><code>{info.data_dir}</code></dd></div>
					<div><dt>Database</dt><dd><code>{info.db_path}</code></dd></div>
					<div><dt>Process runner</dt><dd>{info.process_runner}</dd></div>
					<div><dt>Session TTL</dt><dd>{info.session_ttl_minutes} minutes</dd></div>
					<div><dt>Disk thresholds</dt><dd>{info.disk_warn_percent}% / {info.disk_crit_percent}%</dd></div>
				</dl>
				<p class="text-muted meta">
					Read-only. These values come from the daemon's configuration and environment.
				</p>
			{/if}
		</Card>

		{#if $currentUser?.is_operator}
			<Card title="System dependencies">
				<p class="text-muted meta">
					Runtimes an app needs but Razad cannot bundle. The root password is passed to
					<code>sudo</code> once, never stored, and only accepted from loopback or HTTPS.
				</p>
				{#each deps as d (d.id)}
					<div class="dep">
						<div>
							<strong>{d.label}</strong>
							<p class="text-muted meta">{d.description}</p>
						</div>
						{#if d.installed}
							<span class="chip">Installed</span>
						{:else}
							<Button variant="ghost" onclick={() => pilihDep(d)} disabled={depBusy}>Install</Button>
						{/if}
					</div>
				{/each}
				{#if depPilih}
					<div class="dep-form">
						<p>Install <strong>{depPilih.label}</strong>. Enter the sudo password for this host.</p>
						<input
							type="password"
							autocomplete="current-password"
							placeholder="Root password"
							bind:value={depPassword}
							disabled={depBusy}
						/>
						<div class="aksi">
							<Button onclick={pasangDep} disabled={depBusy || !depPassword}>
								{depBusy ? 'Installing…' : 'Install'}
							</Button>
							<Button variant="ghost" onclick={() => (depPilih = null)} disabled={depBusy}>
								Cancel
							</Button>
						</div>
					</div>
				{/if}
				{#if depError}<p class="banner error">{depError}</p>{/if}
				{#if depStatus?.log && depStatus.state !== 'idle'}
					<pre class="dep-log">{depStatus.log}</pre>
				{/if}
			</Card>
		{/if}

		{#if updateInfo}
			<Card title="Updates">
				<dl class="info dua">
					<div><dt>Current version</dt><dd>{updateInfo.current}</dd></div>
					<div><dt>Latest release</dt><dd>{updateInfo.latest || 'unavailable'}</dd></div>
				</dl>
				{#if updateInfo.available}
					<p class="text-muted meta">
						A newer release is available. Updating replaces the binary and restarts the daemon;
						data, config, and the secret key stay untouched.
					</p>
					{#if updateMessage}<p class="banner success">{updateMessage}</p>{/if}
					<div class="aksi">
						<Button onclick={terapkanUpdate} disabled={updateBusy}>
							{updateBusy ? 'Updating…' : 'Update now'}
						</Button>
						{#if updateInfo.url}
							<a class="text-muted meta" href={updateInfo.url} target="_blank" rel="noreferrer">Release notes</a>
						{/if}
					</div>
				{:else}
					<p class="text-muted meta">This installation is on the latest release.</p>
				{/if}
			</Card>
		{/if}
	</div>
{/if}

<style>
	h1 {
		margin-bottom: 0.25rem;
	}
	.pendahuluan {
		margin-bottom: var(--space-4);
	}
	.grid {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: var(--space-4);
		align-items: start;
	}
	.banner {
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		margin-bottom: var(--space-3);
		font-size: var(--font-size-sm);
	}
	.banner.error {
		border: 1px solid var(--danger);
		color: var(--danger);
		background: color-mix(in srgb, var(--danger) 14%, transparent);
	}
	.banner.success {
		border: 1px solid var(--success, #2ea043);
		color: var(--success, #2ea043);
		background: color-mix(in srgb, var(--success, #2ea043) 12%, transparent);
	}
	.email {
		margin: 0 0 var(--space-3);
		font-family: var(--font-mono, monospace);
		font-size: var(--font-size-sm);
	}
	.info {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(12rem, 1fr));
		gap: var(--space-3);
		margin: 0 0 var(--space-3);
	}
	.info.dua {
		grid-template-columns: repeat(auto-fit, minmax(15rem, 1fr));
	}
	.info dt {
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
		margin-bottom: 0.2rem;
	}
	.info dd {
		margin: 0;
		word-break: break-all;
	}
	.info code {
		background: var(--surface-3);
		padding: 0.15rem 0.35rem;
		border-radius: var(--radius-sm);
		font-size: var(--font-size-xs);
	}
	.baris {
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		gap: var(--space-2);
		margin-bottom: var(--space-2);
	}
	.baris label {
		width: 100%;
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
	}
	.dep {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-3);
		padding: var(--space-2) 0;
		border-top: 1px solid var(--border);
	}
	.dep p {
		margin: 0.15rem 0 0;
	}
	.chip {
		font-size: var(--font-size-xs);
		padding: 0.1rem 0.5rem;
		border-radius: 999px;
		border: 1px solid var(--success, #2ea043);
		color: var(--success, #2ea043);
		white-space: nowrap;
	}
	.dep-form {
		margin-top: var(--space-3);
		padding: var(--space-3);
		border: 1px solid var(--border);
		border-radius: var(--radius-sm);
	}
	.dep-form p {
		margin: 0 0 var(--space-2);
	}
	.dep-form input {
		width: 100%;
		margin-bottom: var(--space-2);
	}
	.dep-log {
		max-height: 16rem;
		overflow: auto;
		white-space: pre-wrap;
		font-size: var(--font-size-xs);
		background: var(--surface-2, #111);
		padding: var(--space-2);
		border-radius: var(--radius-sm);
	}
	input {
		flex: 1;
		min-width: 12rem;
		padding: 0.45rem 0.6rem;
		border-radius: var(--radius-sm);
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
	}
	.form-sandi {
		display: grid;
		grid-template-columns: 1fr;
		gap: 0.35rem;
		max-width: 22rem;
	}
	.form-sandi label {
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
		margin-top: 0.25rem;
	}
	.daftar {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: var(--space-2);
	}
	.daftar li {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-3);
		border: 1px solid var(--border);
		border-radius: var(--radius-md);
		padding: var(--space-2) var(--space-3);
	}
	.sesi li {
		flex-wrap: wrap;
	}
	.sesi-info {
		display: grid;
		gap: 0.15rem;
		min-width: 0;
	}
	.chip {
		display: inline-block;
		margin-left: 0.4rem;
		padding: 0.05rem 0.45rem;
		border-radius: var(--radius-sm);
		background: var(--surface-3);
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
	}
	.chip.current {
		color: var(--success, #2ea043);
	}
	/* Kartu Node memuat daftar panjang; beri satu baris penuh agar tidak
	   menyisakan kolom kanan kosong. */
	.grid :global(.card:last-child) {
		grid-column: 1 / -1;
	}
	@media (max-width: 860px) {
		.grid {
			grid-template-columns: 1fr;
		}
		.grid :global(.card:last-child) {
			grid-column: auto;
		}
	}
</style>
