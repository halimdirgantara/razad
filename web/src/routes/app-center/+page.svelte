<script lang="ts">
	import Button from '$lib/components/Button.svelte';
	import { api } from '$lib/api/client';
	import { currentUser } from '$lib/stores/auth';
	import { onMount } from 'svelte';

	type Package = {
		id: string;
		label: string;
		description: string;
		category: string;
		kind: string;
		installed: boolean;
	};

	type Status = {
		package_id?: string;
		state: string;
		running: boolean;
		output?: string;
		error?: string;
		started_at?: string;
		finished_at?: string;
	};

	let packages = $state<Package[]>([]);
	let status = $state<Status | null>(null);
	let filter = $state('All');
	let search = $state('');
	let loading = $state(true);
	let error = $state('');
	let success = $state('');
	let isOperator = $state(false);
	let poll: ReturnType<typeof setInterval> | null = null;
	let showDetails = $state(false);

	const categories = $derived(['All', ...new Set(packages.map((p) => p.category))]);
	const visible = $derived(
		packages
			.filter((p) => filter === 'All' || p.category === filter)
			.filter((p) => {
				const q = search.trim().toLowerCase();
				return !q || p.label.toLowerCase().includes(q) || p.description.toLowerCase().includes(q);
			})
	);
	const installing = $derived(Boolean(status?.running));
	const installedCount = $derived(packages.filter((p) => p.installed).length);

	async function load() {
		try {
			const res = await api.get<{ packages: Package[] }>('/appcenter/catalog');
			if (res.error) {
				error = res.error.message;
				return;
			}
			packages = res.data?.packages ?? [];
			error = '';
		} catch {
			error = 'Cannot reach the daemon';
		} finally {
			loading = false;
		}
	}

	async function loadStatus() {
		try {
			const res = await api.get<Status>('/appcenter/status');
			if (res.data) {
				const wasRunning = status?.running;
				status = res.data;
				if (wasRunning && !res.data.running) {
					if (poll !== null) {
						clearInterval(poll);
						poll = null;
					}
					await load();
					success =
						res.data.state === 'done'
							? 'Package installed. Its services are disabled until an app uses them.'
							: '';
					if (res.data.state !== 'done') error = res.data.error || 'Install failed';
				}
			}
		} catch {
			/* keep the previous status */
		}
	}

	async function install(pkg: Package) {
		error = '';
		success = '';
		const res = await api.post<Status>('/appcenter/install', { id: pkg.id });
		if (!res.data) {
			error = res.error?.message ?? 'Could not start the install';
			return;
		}
		status = res.data;
		showDetails = false;
		if (!poll) poll = setInterval(() => void loadStatus(), 2500);
	}

	onMount(() => {
		void load();
		void loadStatus();
		const unsubscribe = currentUser.subscribe((u) => {
			isOperator = Boolean(u?.is_operator);
		});
		return () => {
			unsubscribe();
			if (poll !== null) clearInterval(poll);
		};
	});
</script>

<svelte:head><title>App Center — Razad</title></svelte:head>

<div class="kepala">
	<div>
		<h1>App Center</h1>
		<p class="text-muted meta">
			Install host runtimes, database engines, PHP extensions, and command-line tools that
			applications need. Packages come from a fixed operator catalog; services are disabled
			after install so they do not bind their default ports.
		</p>
	</div>
	<span class="jumlah">{installedCount} of {packages.length} installed</span>
</div>

{#if error}<div class="banner error">{error}</div>{/if}
{#if success}<div class="banner ok">{success}</div>{/if}

{#if status && status.state !== 'idle'}
	<div class="status" class:running={status.running} class:failed={status.state === 'failed'}>
		<div class="status-head">
			<strong>
				{status.running ? 'Installing' : status.state === 'done' ? 'Installed' : 'Install failed'}
				{status.package_id ? `: ${status.package_id}` : ''}
			</strong>
			{#if status.running}<span class="dot"></span>{/if}
		</div>
		{#if status.error}<p class="status-error">{status.error}</p>{/if}
		{#if status.running || status.state === 'failed' || showDetails}
			{#if status.output}<pre>{status.output}</pre>{/if}
		{/if}
		{#if !status.running && status.output}
			<button class="detail" onclick={() => (showDetails = !showDetails)}>
				{showDetails ? 'Hide details' : 'Show details'}
			</button>
		{/if}
	</div>
{/if}

<div class="toolbar">
	<div class="chips">
		{#each categories as cat}
			<button class="chip" class:active={filter === cat} onclick={() => (filter = cat)}>{cat}</button>
		{/each}
	</div>
	<input class="cari" type="search" placeholder="Search packages" bind:value={search} />
</div>

{#if loading}
	<p class="text-muted">Loading catalog…</p>
{:else}
	<div class="grid">
		{#each visible as pkg (pkg.id)}
			<article class="kartu" class:terpasang={pkg.installed}>
				<div class="kartu-head">
					<h2>{pkg.label}</h2>
					<span class="chip kecil">{pkg.kind}</span>
				</div>
				<p class="desc">{pkg.description}</p>
				<div class="kartu-foot">
					<span class="kategori">{pkg.category}</span>
					{#if pkg.installed}
						<span class="pasang">Installed</span>
					{:else if isOperator}
						<Button
							size="sm"
							variant="secondary"
							disabled={installing}
							onclick={() => install(pkg)}>Install</Button
						>
					{:else}
						<span class="text-muted meta">Operator only</span>
					{/if}
				</div>
			</article>
		{:else}
			<p class="text-muted">No packages match this filter.</p>
		{/each}
	</div>
{/if}

<p class="text-muted meta kaki">
	Installs run through the privileged root helper with a fixed package ID. The panel never sends a
	package name or shell command.
</p>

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
	.jumlah {
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
		white-space: nowrap;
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
	.banner.ok {
		border-color: var(--success, #2e7d32);
		color: var(--success, #2e7d32);
		background: color-mix(in srgb, var(--success, #2e7d32) 12%, transparent);
	}
	.status {
		border: 1px solid var(--border);
		border-radius: var(--radius-md);
		padding: var(--space-3);
		margin-bottom: var(--space-4);
		background: var(--surface);
	}
	.status.failed {
		border-color: var(--danger);
	}
	.status-head {
		display: flex;
		align-items: center;
		gap: var(--space-2);
	}
	.dot {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--accent);
		animation: pulse 1.2s infinite;
	}
	@keyframes pulse {
		50% { opacity: 0.35; }
	}
	.status-error {
		color: var(--danger);
		margin: var(--space-2) 0 0;
		font-size: var(--font-size-sm);
	}
	.detail {
		margin-top: var(--space-2);
		background: transparent;
		border: 0;
		padding: 0;
		color: var(--text-secondary);
		font-size: var(--font-size-xs);
		text-decoration: underline;
		cursor: pointer;
	}
	pre {
		max-height: 220px;
		overflow: auto;
		margin: var(--space-2) 0 0;
		padding: var(--space-2);
		background: var(--surface-muted, #f4f4f4);
		border-radius: var(--radius-sm);
		font-size: var(--font-size-xs);
		white-space: pre-wrap;
	}
	.toolbar {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-3);
		margin-bottom: var(--space-3);
		flex-wrap: wrap;
	}
	.chips {
		display: flex;
		gap: var(--space-1);
		flex-wrap: wrap;
	}
	.chip {
		border: 1px solid var(--border);
		background: transparent;
		color: var(--text-secondary);
		border-radius: 999px;
		padding: 0.3rem 0.7rem;
		font-size: var(--font-size-xs);
		cursor: pointer;
	}
	.chip.active {
		border-color: var(--accent);
		color: var(--text);
		background: color-mix(in srgb, var(--accent) 12%, transparent);
	}
	.chip.kecil {
		cursor: default;
		padding: 0.15rem 0.5rem;
	}
	.cari {
		min-width: 220px;
		padding: 0.45rem 0.65rem;
		border: 1px solid var(--border);
		border-radius: var(--radius-sm);
		background: var(--surface);
		color: var(--text);
	}
	.grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
		gap: var(--space-3);
	}
	.kartu {
		border: 1px solid var(--border);
		border-radius: var(--radius-md);
		padding: var(--space-3);
		background: var(--surface);
		display: flex;
		flex-direction: column;
		min-height: 150px;
	}
	.kartu.terpasang {
		border-color: color-mix(in srgb, var(--success, #2e7d32) 45%, var(--border));
	}
	.kartu-head {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: var(--space-2);
	}
	h2 {
		font-size: var(--font-size-base);
		margin: 0;
	}
	.desc {
		flex: 1;
		font-size: var(--font-size-sm);
		color: var(--text-secondary);
		margin: var(--space-2) 0;
	}
	.kartu-foot {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
	}
	.kategori {
		font-size: var(--font-size-xs);
		color: var(--text-muted);
	}
	.pasang {
		font-size: var(--font-size-xs);
		font-weight: var(--font-weight-semibold);
		color: var(--success, #2e7d32);
	}
	.kaki {
		margin-top: var(--space-4);
	}
	@media (max-width: 720px) {
		.kepala {
			flex-direction: column;
		}
		.cari {
			width: 100%;
			min-width: 0;
		}
	}
</style>
