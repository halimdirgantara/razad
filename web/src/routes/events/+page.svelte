<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
	import { api } from '$lib/api/client';

	type Event = {
		id: string;
		kind: 'audit' | 'deployment' | 'job';
		severity: 'info' | 'warn' | 'error';
		title: string;
		detail: string;
		ref_id: string;
		occurred_at: string;
	};

	let daftar = $state<Event[]>([]);
	let memuat = $state(true);
	let error = $state('');
	let jenis = $state('');
	let tingkat = $state('');
	let baris = $state(100);

	const tautan: Record<string, (e: Event) => string> = {
		deployment: (e) => `/apps/${e.ref_id}`,
		job: () => '/jobs',
		audit: () => '/audit'
	};

	function waktu(iso: string) {
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return '—';
		return d.toLocaleString('en-GB', {
			day: '2-digit',
			month: 'short',
			hour: '2-digit',
			minute: '2-digit',
			second: '2-digit'
		});
	}

	async function muat() {
		memuat = true;
		error = '';
		const q = new URLSearchParams();
		if (jenis) q.set('kind', jenis);
		if (tingkat) q.set('severity', tingkat);
		q.set('limit', String(baris));
		try {
			const res = await api.get<{ events: Event[] }>(`/events?${q.toString()}`);
			if (res.error) {
				error = res.error.message;
				return;
			}
			daftar = res.data?.events ?? [];
		} catch {
			error = 'Cannot reach the daemon';
		} finally {
			memuat = false;
		}
	}

	// Memuat ulang setiap filter berubah, tanpa perlu handler onchange.
	$effect(() => {
		jenis;
		tingkat;
		baris;
		muat();
	});
</script>

<svelte:head><title>Events — Razad</title></svelte:head>

<div class="kepala">
	<div>
		<h1>Events</h1>
		<p class="text-muted meta">
			One feed for what happened recently: audit actions, deployment runs, and background jobs.
		</p>
	</div>
	<Button variant="secondary" size="sm" onclick={muat}>Refresh</Button>
</div>

<div class="filter">
	<label>
		Source
		<select bind:value={jenis}>
			<option value="">All sources</option>
			<option value="audit">Audit actions</option>
			<option value="deployment">Deployments</option>
			<option value="job">Background jobs</option>
		</select>
	</label>
	<label>
		Level
		<select bind:value={tingkat}>
			<option value="">All levels</option>
			<option value="info">Info</option>
			<option value="error">Error</option>
		</select>
	</label>
	<label>
		Rows
		<select bind:value={baris}>
			<option value={50}>50</option>
			<option value={100}>100</option>
			<option value={200}>200</option>
		</select>
	</label>
</div>

{#if error}
	<div class="banner error">{error}</div>
{/if}

<Card title={`Activity (${daftar.length})`}>
	{#if memuat}
		<p class="text-muted">Loading…</p>
	{:else if daftar.length === 0}
		<div class="kosong">
			<p class="judul-kosong">Nothing here yet</p>
			<p class="text-muted meta">
				Deploy an app, run a job, or change a setting and the event will appear in this feed.
			</p>
		</div>
	{:else}
		<ul class="feed">
			{#each daftar as e (e.id)}
				<li>
					<span class="waktu">{waktu(e.occurred_at)}</span>
					<span class="chip {e.severity}">{e.severity}</span>
					<span class="chip jenis">{e.kind}</span>
					<span class="isi">
						<a href={tautan[e.kind](e)}>{e.title}</a>
						{#if e.detail}<span class="text-muted detail">{e.detail}</span>{/if}
					</span>
				</li>
			{/each}
		</ul>
	{/if}
</Card>

<style>
	h1 {
		margin-bottom: 0.25rem;
	}
	.kepala {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: var(--space-3);
		margin-bottom: var(--space-4);
	}
	.filter {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3);
		margin-bottom: var(--space-4);
	}
	.filter label {
		display: grid;
		gap: 0.25rem;
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
	}
	.filter select {
		padding: 0.4rem 0.5rem;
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
	.feed {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
	}
	.feed li {
		display: grid;
		grid-template-columns: 9.5rem 4.5rem 6rem 1fr;
		align-items: baseline;
		gap: var(--space-2);
		padding: 0.55rem 0;
		border-bottom: 1px solid var(--border);
	}
	.feed li:last-child {
		border-bottom: 0;
	}
	.waktu {
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
		font-variant-numeric: tabular-nums;
	}
	.chip {
		justify-self: start;
		padding: 0.05rem 0.45rem;
		border-radius: var(--radius-sm);
		background: var(--surface-3);
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
	}
	.chip.error {
		color: var(--danger);
	}
	.isi {
		display: grid;
		gap: 0.1rem;
		min-width: 0;
	}
	.isi a {
		color: var(--text);
		text-decoration: none;
		font-size: var(--font-size-sm);
	}
	.isi a:hover {
		text-decoration: underline;
	}
	.detail {
		overflow-wrap: anywhere;
	}
	.kosong {
		padding: var(--space-8) var(--space-4);
		text-align: center;
	}
	.judul-kosong {
		font-weight: var(--font-weight-medium);
		margin-bottom: 0.25rem;
	}
	@media (max-width: 720px) {
		.feed li {
			grid-template-columns: 1fr auto auto;
		}
		.isi {
			grid-column: 1 / -1;
		}
	}
</style>
