<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
	import { api, unduhBerkas } from '$lib/api/client';
	import { onMount } from 'svelte';

	type Backup = {
		id: string;
		kind: string;
		filename: string;
		size_bytes: number;
		status: string;
		created_at: string;
		finished_at?: string;
		error?: string;
	};

	type DiskUsage = {
		path: string;
		level: 'ok' | 'warn' | 'crit';
		percent: number;
		warn_percent: number;
		crit_percent: number;
		total_bytes: number;
		used_bytes: number;
		free_bytes: number;
		data_dir_bytes: number;
		backups_bytes: number;
		database_bytes: number;
		checked_at: string;
	};

	const KINDS: Record<string, string> = {
		database: 'Database',
		data: 'Data directory'
	};

	let daftar = $state<Backup[]>([]);
	let memuat = $state(true);
	let error = $state('');
	let sukses = $state('');
	let sedangBuat = $state(false);
	let kindBaru = $state('database');
	let kapasitas = $state<DiskUsage | null>(null);
	let sibukId = $state('');

	function ukuran(bytes: number) {
		if (bytes < 1024) return `${bytes} B`;
		if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
		if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
		return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
	}

	function waktu(nilai: string) {
		const d = new Date(nilai);
		if (Number.isNaN(d.getTime())) return '—';
		return d.toLocaleString('en-GB', {
			day: '2-digit',
			month: 'short',
			hour: '2-digit',
			minute: '2-digit'
		});
	}

	async function muat() {
		memuat = true;
		try {
			const res = await api.get<Backup[]>('/backups?limit=50');
			if (res.data) {
				daftar = res.data;
				error = '';
			} else {
				error = res.error?.message ?? 'Failed to load backups';
			}
		} catch {
			error = 'Cannot reach daemon';
		} finally {
			memuat = false;
		}
	}

	const LEVEL_LABEL: Record<string, string> = {
		ok: 'Sehat',
		warn: 'Hampir penuh',
		crit: 'Kritis'
	};

	async function muatKapasitas() {
		try {
			const res = await api.get<DiskUsage>('/system/disk');
			if (res.data) kapasitas = res.data;
		} catch {
			kapasitas = null;
		}
	}

	async function buatBackup() {
		sedangBuat = true;
		error = '';
		sukses = '';
		try {
			const res = await api.post<Backup>('/backups', { kind: kindBaru });
			if (!res.data) {
				error = res.error?.message ?? 'Backup failed';
				return;
			}
			sukses = `${res.data.filename} dibuat (${ukuran(res.data.size_bytes)}).`;
			await muat();
			await muatKapasitas();
		} finally {
			sedangBuat = false;
		}
	}

	async function unduh(b: Backup) {
		sibukId = b.id;
		error = '';
		try {
			const res = await unduhBerkas(`/backups/${b.id}/download`);
			if (!res.blob) {
				error = res.error?.message ?? 'Download failed';
				return;
			}
			const url = URL.createObjectURL(res.blob);
			const a = document.createElement('a');
			a.href = url;
			a.download = res.filename ?? b.filename;
			document.body.appendChild(a);
			a.click();
			a.remove();
			URL.revokeObjectURL(url);
		} finally {
			sibukId = '';
		}
	}

	async function hapus(b: Backup) {
		if (!confirm(`Delete ${b.filename}?`)) return;
		sibukId = b.id;
		error = '';
		try {
			const res = await api.delete(`/backups/${b.id}`);
			if (res.error) {
				error = res.error.message;
				return;
			}
			daftar = daftar.filter((x) => x.id !== b.id);
			sukses = `${b.filename} dihapus.`;
		} finally {
			sibukId = '';
		}
	}

	onMount(() => {
		muat();
		muatKapasitas();
	});
</script>

<svelte:head>
	<title>Backups · Razad</title>
</svelte:head>

<h1>Backups</h1>
<p class="text-muted lead">
	A database backup uses SQLite's own snapshot, so it stays consistent while the daemon keeps
	writing. A data backup packs the whole data directory with a fresh database snapshot inside it.
	The newest seven are kept; older ones are removed automatically.
</p>

{#if kapasitas}
	<Card title="Kapasitas disk">
		<div class="disk">
			<div class="disk-angka">
				<span class="persen" class:warning={kapasitas.level === 'warn'} class:kritis={kapasitas.level === 'crit'}>
					{kapasitas.percent.toFixed(1)}%
				</span>
				<span class="badge" class:warning={kapasitas.level === 'warn'} class:kritis={kapasitas.level === 'crit'}>
					{LEVEL_LABEL[kapasitas.level]}
				</span>
			</div>
			<div class="bar" role="img" aria-label={`Disk ${kapasitas.percent}% terpakai`}>
				<div
					class="isi"
					class:warning={kapasitas.level === 'warn'}
					class:kritis={kapasitas.level === 'crit'}
					style={`width: ${Math.min(kapasitas.percent, 100)}%`}
				></div>
			</div>
			<p class="text-muted meta">
				{ukuran(kapasitas.used_bytes)} terpakai, {ukuran(kapasitas.free_bytes)} bebas dari
				{ukuran(kapasitas.total_bytes)} · peringatan {kapasitas.warn_percent}%, kritis
				{kapasitas.crit_percent}%
			</p>
			<div class="rincian text-muted meta">
				<span>database {ukuran(kapasitas.database_bytes)}</span>
				<span>arsip {ukuran(kapasitas.backups_bytes)}</span>
				<span>direktori data {ukuran(kapasitas.data_dir_bytes)}</span>
			</div>
			{#if kapasitas.level !== 'ok'}
				<p class="saran">
					{kapasitas.level === 'crit'
						? 'Ruang hampir habis. Hapus arsip lama atau pindahkan direktori data ke volume yang lebih besar.'
						: 'Ruang mulai menipis. Backup harian tetap berjalan, tetapi sebaiknya siapkan ruang tambahan.'}
				</p>
			{/if}
		</div>
	</Card>
{/if}

{#if error}
	<div class="banner error">{error}</div>
{/if}
{#if sukses}
	<div class="banner success">{sukses}</div>
{/if}

<Card title="Take a backup">
	<div class="ambil">
		<label>
			<span>Kind</span>
			<select bind:value={kindBaru} disabled={sedangBuat}>
				{#each Object.entries(KINDS) as [kind, label]}
					<option value={kind}>{label}</option>
				{/each}
			</select>
		</label>
		<Button variant="primary" disabled={sedangBuat} onclick={buatBackup}>
			{sedangBuat ? 'Working…' : 'Back up now'}
		</Button>
	</div>
	<p class="text-muted meta hint">
		Restoring is a CLI step while the daemon is stopped:
		<code>razad-daemon -restore &lt;file&gt;</code>. The current database is copied aside first.
	</p>
</Card>

<Card title="Archives">
	{#if memuat}
		<p class="text-muted">Loading…</p>
	{:else if daftar.length === 0}
		<div class="empty">
			<p class="empty-title">No backups yet</p>
			<p class="text-muted meta">Take the first one above, or let the scheduled job do it daily.</p>
		</div>
	{:else}
		<ul class="daftar">
			{#each daftar as b (b.id)}
				<li>
					<div class="baris">
						<div class="info">
							<span class="nama">{b.filename}</span>
							<span class="text-muted meta">
								{KINDS[b.kind] ?? b.kind} · {ukuran(b.size_bytes)} · {waktu(b.created_at)}
								{#if b.status === 'failed'}· <span class="gagal">{b.error || 'failed'}</span>{/if}
							</span>
						</div>
						<div class="aksi">
							<span class="badge" class:gagal={b.status === 'failed'} class:jalan={b.status === 'running'}>
								{b.status}
							</span>
							<Button
								variant="secondary"
								size="sm"
								disabled={sibukId === b.id || b.status !== 'success'}
								onclick={() => unduh(b)}
							>
								Download
							</Button>
							<Button
								variant="danger"
								size="sm"
								disabled={sibukId === b.id}
								onclick={() => hapus(b)}
							>
								Delete
							</Button>
						</div>
					</div>
				</li>
			{/each}
		</ul>
	{/if}
</Card>

<style>
	h1 {
		margin-bottom: var(--space-4);
	}
	.lead {
		max-width: 72ch;
		margin-bottom: var(--space-4);
	}
	.disk {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.disk-angka {
		display: flex;
		align-items: baseline;
		gap: var(--space-3);
	}
	.persen {
		font-size: 2rem;
		font-weight: var(--font-weight-medium);
		line-height: 1;
	}
	.persen.warning {
		color: var(--warning, #d29922);
	}
	.persen.kritis {
		color: var(--danger);
	}
	.bar {
		height: 0.5rem;
		border-radius: 999px;
		background: var(--surface-3);
		overflow: hidden;
	}
	.bar .isi {
		height: 100%;
		background: var(--success, #2ea043);
	}
	.bar .isi.warning {
		background: var(--warning, #d29922);
	}
	.bar .isi.kritis {
		background: var(--danger);
	}
	.badge.warning {
		color: var(--warning, #d29922);
		background: color-mix(in srgb, var(--warning, #d29922) 16%, transparent);
	}
	.badge.kritis {
		color: var(--danger);
		background: color-mix(in srgb, var(--danger) 16%, transparent);
	}
	.rincian {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3);
	}
	.saran {
		margin-top: var(--space-2);
		font-size: var(--font-size-sm);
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
	.ambil {
		display: flex;
		align-items: end;
		gap: var(--space-3);
		flex-wrap: wrap;
	}
	.ambil label {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}
	.ambil label span {
		font-size: var(--font-size-sm);
		color: var(--text-secondary);
	}
	select {
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
	}
	.hint {
		margin-top: var(--space-3);
	}
	.daftar {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: var(--space-2);
	}
	.daftar li {
		border: 1px solid var(--border);
		border-radius: var(--radius-md);
		padding: var(--space-3);
	}
	.baris {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-3);
		flex-wrap: wrap;
	}
	.info {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
		min-width: 0;
	}
	.nama {
		font-family: var(--font-mono);
		font-size: var(--font-size-sm);
		word-break: break-all;
	}
	.aksi {
		display: flex;
		align-items: center;
		gap: var(--space-2);
	}
	.badge {
		padding: 0.25rem 0.5rem;
		border-radius: var(--radius-sm);
		background: var(--surface-3);
		color: var(--success, #2ea043);
		font-size: var(--font-size-xs);
	}
	.badge.jalan {
		color: var(--text-secondary);
	}
	.badge.gagal,
	.gagal {
		color: var(--danger);
	}
	.empty {
		padding: var(--space-10) var(--space-4);
		text-align: center;
	}
	.empty-title {
		font-size: var(--font-size-base);
		font-weight: var(--font-weight-medium);
	}
	@media (max-width: 700px) {
		.baris {
			align-items: flex-start;
			flex-direction: column;
		}
	}
</style>
