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

	onMount(muat);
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
