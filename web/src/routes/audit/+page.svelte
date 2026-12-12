<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
	import { api } from '$lib/api/client';
	import { onMount } from 'svelte';

	type AuditEvent = {
		id: string;
		actor_user_id: string;
		action: string;
		entity_type: string;
		entity_id: string;
		metadata: string;
		created_at: string;
	};

	let daftar = $state<AuditEvent[]>([]);
	let memuat = $state(true);
	let error = $state('');
	let aksi = $state('');
	let tipeEntitas = $state('');
	let batas = $state('50');
	let bukaMeta = $state<string | null>(null);

	function waktu(nilai: string) {
		const d = new Date(nilai);
		if (Number.isNaN(d.getTime())) return '—';
		return d.toLocaleString('en-GB', {
			day: '2-digit',
			month: 'short',
			year: 'numeric',
			hour: '2-digit',
			minute: '2-digit',
			second: '2-digit'
		});
	}

	function metaRapi(meta: string) {
		try {
			return JSON.stringify(JSON.parse(meta), null, 2);
		} catch {
			return meta;
		}
	}

	async function muat() {
		memuat = true;
		const q = new URLSearchParams();
		q.set('limit', batas);
		if (aksi.trim()) q.set('action', aksi.trim());
		if (tipeEntitas.trim()) q.set('entity_type', tipeEntitas.trim());

		try {
			const res = await api.get<AuditEvent[]>(`/audit/events?${q.toString()}`);
			if (res.data) {
				daftar = res.data;
				error = '';
			} else {
				error = res.error?.message ?? 'Failed to load audit events';
			}
		} catch {
			error = 'Cannot reach daemon';
		} finally {
			memuat = false;
		}
	}

	function reset() {
		aksi = '';
		tipeEntitas = '';
		batas = '50';
		muat();
	}

	onMount(muat);
</script>

<svelte:head>
	<title>Audit Log · Razad</title>
</svelte:head>

<h1>Audit Log</h1>
<p class="text-muted lead">
	Privileged actions the daemon recorded for your account: deploys, rollbacks, config changes, and
	login events. Newest first. Each entry carries the identifiers it touched, never secrets.
</p>

{#if error}
	<div class="banner error">{error}</div>
{/if}

<form
	class="kendali"
	onsubmit={(e) => {
		e.preventDefault();
		muat();
	}}
>
	<label>
		<span class="text-muted meta">Aksi</span>
		<input bind:value={aksi} placeholder="app.deploy" />
	</label>
	<label>
		<span class="text-muted meta">Tipe entitas</span>
		<input bind:value={tipeEntitas} placeholder="app" />
	</label>
	<label>
		<span class="text-muted meta">Baris</span>
		<select bind:value={batas}>
			<option value="25">25</option>
			<option value="50">50</option>
			<option value="100">100</option>
			<option value="200">200</option>
		</select>
	</label>
	<div class="tombol">
		<Button type="submit" variant="primary" size="sm" disabled={memuat}>Terapkan</Button>
		<Button variant="ghost" size="sm" disabled={memuat} onclick={reset}>Reset</Button>
	</div>
</form>

<Card title="Audit Trail">
	{#if memuat}
		<p class="text-muted">Loading…</p>
	{:else if daftar.length === 0}
		<div class="kosong">
			<p class="kosong-judul">Belum ada catatan</p>
			<p class="text-muted meta">
				Coba longgarkan filter, atau lakukan aksi seperti deploy dan rollback lalu muat ulang.
			</p>
		</div>
	{:else}
		<div class="tabel">
			<div class="kepala text-muted meta">
				<span>Waktu</span>
				<span>Aksi</span>
				<span>Entitas</span>
				<span>Metadata</span>
			</div>
			{#each daftar as e (e.id)}
				<div class="baris">
					<span class="waktu">{waktu(e.created_at)}</span>
					<span class="aksi-teks">{e.action}</span>
					<span class="entitas">
						{e.entity_type}
						<code>{e.entity_id.slice(0, 8)}</code>
					</span>
					<span class="meta">
						{#if e.metadata && e.metadata !== '{}' && e.metadata !== 'null'}
							<Button
								variant="ghost"
								size="sm"
								onclick={() => (bukaMeta = bukaMeta === e.id ? null : e.id)}
							>
								{bukaMeta === e.id ? 'Tutup' : 'Lihat'}
							</Button>
						{:else}
							<span class="text-muted">—</span>
						{/if}
					</span>
					{#if bukaMeta === e.id}
						<pre class="isi-meta">{metaRapi(e.metadata)}</pre>
					{/if}
				</div>
			{/each}
		</div>
	{/if}
</Card>

<style>
	h1 {
		margin-bottom: var(--space-4);
	}
	.lead {
		max-width: 72ch;
		margin-bottom: var(--space-3);
	}
	.banner {
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		margin-bottom: var(--space-3);
		font-size: var(--font-size-sm);
		border: 1px solid var(--danger);
		color: var(--danger);
		background: color-mix(in srgb, var(--danger) 14%, transparent);
	}
	.kendali {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-end;
		gap: var(--space-3);
		margin-bottom: var(--space-3);
	}
	.kendali label {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}
	input,
	select {
		padding: 0.4rem 0.6rem;
		border-radius: var(--radius-sm);
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
		min-width: 9rem;
	}
	.tombol {
		display: flex;
		gap: var(--space-2);
	}
	.tabel {
		display: flex;
		flex-direction: column;
	}
	.kepala,
	.baris {
		display: grid;
		grid-template-columns: 12rem minmax(8rem, 1fr) 12rem 6rem;
		gap: var(--space-3);
		align-items: center;
		padding: var(--space-2) 0;
	}
	.kepala {
		border-bottom: 1px solid var(--border);
	}
	.baris {
		border-bottom: 1px solid var(--border);
		font-size: var(--font-size-sm);
	}
	.baris:last-child {
		border-bottom: none;
	}
	.waktu {
		color: var(--text-secondary);
		white-space: nowrap;
	}
	.aksi-teks {
		font-family: var(--font-mono, monospace);
	}
	.entitas code {
		background: var(--surface-3);
		padding: 0.1rem 0.35rem;
		border-radius: var(--radius-sm);
		margin-left: 0.25rem;
	}
	.isi-meta {
		grid-column: 1 / -1;
		margin: 0 0 var(--space-2);
		padding: var(--space-3);
		border-radius: var(--radius-sm);
		background: var(--surface-3);
		font-size: var(--font-size-xs);
		white-space: pre-wrap;
		max-height: 16rem;
		overflow: auto;
	}
	.kosong {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-10) var(--space-4);
		text-align: center;
	}
	.kosong-judul {
		font-weight: var(--font-weight-medium);
	}
	@media (max-width: 820px) {
		.kepala {
			display: none;
		}
		.baris {
			grid-template-columns: 1fr auto;
			row-gap: 0.35rem;
			padding: var(--space-3) 0;
		}
		.waktu {
			grid-column: 1 / -1;
			order: -1;
		}
	}
</style>
