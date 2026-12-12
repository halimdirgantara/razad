<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
	import { api } from '$lib/api/client';
	import { onMount } from 'svelte';

	type Deployment = {
		id: string;
		app_id: string;
		app_name?: string;
		version: string;
		status: string;
		log?: string;
		created_at: string;
		updated_at: string;
	};

	const STATUS: Record<string, { label: string; tone: string }> = {
		success: { label: 'Success', tone: 'ok' },
		failed: { label: 'Failed', tone: 'bad' },
		running: { label: 'Running', tone: 'busy' },
		pending: { label: 'Pending', tone: 'idle' },
		created: { label: 'Created', tone: 'idle' }
	};

	let daftar = $state<Deployment[]>([]);
	let memuat = $state(true);
	let error = $state('');
	let sukses = $state('');
	let saring = $state('all');
	let sibukId = $state('');
	let bukaLog = $state<string | null>(null);

	let tampil = $derived(
		saring === 'all' ? daftar : daftar.filter((d) => d.status === saring)
	);

	let ringkasan = $derived({
		success: daftar.filter((d) => d.status === 'success').length,
		failed: daftar.filter((d) => d.status === 'failed').length,
		running: daftar.filter((d) => d.status === 'running').length
	});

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

	function namaApp(d: Deployment) {
		return d.app_name?.trim() || d.app_id.slice(0, 8);
	}

	async function muat() {
		memuat = true;
		try {
			const res = await api.get<Deployment[]>('/deployments');
			if (res.data) {
				daftar = res.data;
				error = '';
			} else {
				error = res.error?.message ?? 'Failed to load deployments';
			}
		} catch {
			error = 'Cannot reach daemon';
		} finally {
			memuat = false;
		}
	}

	async function rollback(d: Deployment) {
		if (!confirm(`Roll back ${namaApp(d)} to ${d.version}? This starts a new deployment.`)) {
			return;
		}
		sibukId = d.id;
		error = '';
		sukses = '';
		try {
			const res = await api.post<{ new_deployment: string }>(`/deployments/${d.id}/rollback`);
			if (!res.data) {
				error = res.error?.message ?? 'Rollback failed';
				return;
			}
			sukses = `Rollback ${namaApp(d)} ke ${d.version} dijadwalkan (deployment ${res.data.new_deployment.slice(0, 8)}).`;
			await muat();
		} finally {
			sibukId = '';
		}
	}

	onMount(muat);
</script>

<svelte:head>
	<title>Deployments · Razad</title>
</svelte:head>

<h1>Deployments</h1>
<p class="text-muted lead">
	Every deploy across your apps, newest first. A successful deployment can be rolled back to; the
	daemon starts a new deployment from that version instead of editing history.
</p>

<div class="ringkas">
	<span class="chip ok">{ringkasan.success} berhasil</span>
	<span class="chip bad">{ringkasan.failed} gagal</span>
	<span class="chip busy">{ringkasan.running} berjalan</span>
</div>

{#if error}
	<div class="banner error">{error}</div>
{/if}
{#if sukses}
	<div class="banner success">{sukses}</div>
{/if}

<div class="kendali">
	<label>
		<span class="text-muted meta">Status</span>
		<select bind:value={saring}>
			<option value="all">Semua</option>
			<option value="success">Berhasil</option>
			<option value="failed">Gagal</option>
			<option value="running">Berjalan</option>
			<option value="pending">Menunggu</option>
		</select>
	</label>
	<Button variant="secondary" size="sm" disabled={memuat} onclick={muat}>Refresh</Button>
</div>

<Card title="Riwayat">
	{#if memuat}
		<p class="text-muted">Loading…</p>
	{:else if daftar.length === 0}
		<div class="kosong">
			<p class="kosong-judul">No deployments yet</p>
			<p class="text-muted meta">
				Deploy an application from the Applications page; its history shows up here.
			</p>
			<a href="/apps"><Button variant="primary" size="sm">Go to Applications</Button></a>
		</div>
	{:else if tampil.length === 0}
		<div class="kosong">
			<p class="kosong-judul">Tidak ada deployment dengan status ini</p>
			<p class="text-muted meta">Ubah filter status untuk melihat yang lain.</p>
		</div>
	{:else}
		<ul class="daftar">
			{#each tampil as d (d.id)}
				<li>
					<div class="baris">
						<div class="utama">
							<span class="app">{namaApp(d)}</span>
							<span class="text-muted meta">versi {d.version} · {waktu(d.created_at)}</span>
						</div>
						<span
							class="status"
							class:ok={STATUS[d.status]?.tone === 'ok'}
							class:bad={STATUS[d.status]?.tone === 'bad'}
							class:busy={STATUS[d.status]?.tone === 'busy'}
						>
							{STATUS[d.status]?.label ?? d.status}
						</span>
						<div class="aksi">
							{#if d.log}
								<Button
									variant="ghost"
									size="sm"
									onclick={() => (bukaLog = bukaLog === d.id ? null : d.id)}
								>
									{bukaLog === d.id ? 'Sembunyikan log' : 'Lihat log'}
								</Button>
							{/if}
							<Button
								variant="secondary"
								size="sm"
								disabled={d.status !== 'success' || sibukId === d.id}
								onclick={() => rollback(d)}
							>
								{sibukId === d.id ? 'Menjadwalkan…' : 'Rollback'}
							</Button>
						</div>
					</div>
					{#if bukaLog === d.id && d.log}
						<pre class="log">{d.log}</pre>
					{/if}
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
		margin-bottom: var(--space-3);
	}
	.ringkas {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin-bottom: var(--space-3);
	}
	.chip {
		padding: 0.25rem 0.6rem;
		border-radius: 999px;
		font-size: var(--font-size-xs);
		background: var(--surface-3);
		color: var(--text-secondary);
	}
	.chip.ok {
		color: var(--success, #2ea043);
	}
	.chip.bad {
		color: var(--danger);
	}
	.chip.busy {
		color: var(--warning, #d29922);
	}
	.kendali {
		display: flex;
		align-items: flex-end;
		gap: var(--space-3);
		margin-bottom: var(--space-3);
	}
	.kendali label {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}
	select {
		padding: 0.4rem 0.6rem;
		border-radius: var(--radius-sm);
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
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
		gap: var(--space-3);
		flex-wrap: wrap;
	}
	.utama {
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
		min-width: 12rem;
		flex: 1;
	}
	.app {
		font-weight: var(--font-weight-medium);
	}
	.status {
		padding: 0.25rem 0.55rem;
		border-radius: var(--radius-sm);
		background: var(--surface-3);
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
	}
	.status.ok {
		color: var(--success, #2ea043);
	}
	.status.bad {
		color: var(--danger);
	}
	.status.busy {
		color: var(--warning, #d29922);
	}
	.aksi {
		display: flex;
		gap: var(--space-2);
	}
	.log {
		margin-top: var(--space-3);
		padding: var(--space-3);
		border-radius: var(--radius-sm);
		background: var(--surface-3);
		font-size: var(--font-size-xs);
		white-space: pre-wrap;
		max-height: 18rem;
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
	@media (max-width: 720px) {
		.baris {
			align-items: flex-start;
		}
		.aksi {
			width: 100%;
		}
	}
</style>
