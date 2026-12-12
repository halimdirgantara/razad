<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import { api } from '$lib/api/client';
	import { onMount } from 'svelte';

	type Policy = {
		id: string;
		title: string;
		value: string;
		scope: string;
		source: string;
		enforcement: string;
		status: string;
	};

	let daftar = $state<Policy[]>([]);
	let editable = $state(false);
	let memuat = $state(true);
	let error = $state('');

	async function muat() {
		try {
			const res = await api.get<{ policies: Policy[]; editable: boolean }>('/policies');
			if (res.error) {
				error = res.error.message;
				return;
			}
			daftar = res.data?.policies ?? [];
			editable = res.data?.editable ?? false;
		} catch {
			error = 'Cannot reach the daemon';
		} finally {
			memuat = false;
		}
	}

	onMount(muat);
</script>

<svelte:head><title>Policies — Razad</title></svelte:head>

<h1>Policies</h1>
<p class="text-muted meta pendahuluan">
	The guardrails this daemon enforces today. Each row names where the value comes from and what
	actually applies it, so the page cannot describe a rule the code does not run.
</p>

{#if error}
	<div class="banner error">{error}</div>
{:else}
	<div class="banner info">
		Read-only. Values marked <strong>config</strong> come from the daemon's configuration or
		environment; change them there and restart. Marked <strong>built-in</strong> values are
		constants in the code.
	</div>
{/if}

<Card title={`Enforced policies (${daftar.length})`}>
	{#if memuat}
		<p class="text-muted">Loading…</p>
	{:else}
		<ul class="daftar">
			{#each daftar as p (p.id)}
				<li>
					<div class="judul">
						<strong>{p.title}</strong>
						<span class="chip">{p.scope}</span>
						<span class="chip sumber">{p.source}</span>
					</div>
					<p class="nilai">{p.value}</p>
					<p class="text-muted meta diterapkan">{p.enforcement}</p>
					<span class="status" class:aktif={p.status === 'active'}>
						{p.status === 'active' ? 'active' : p.status}
					</span>
				</li>
			{/each}
		</ul>
		{#if editable}
			<p class="text-muted meta">Editing arrives with per-organization policy storage.</p>
		{/if}
	{/if}
</Card>

<style>
	h1 {
		margin-bottom: 0.25rem;
	}
	.pendahuluan {
		max-width: 60ch;
		margin-bottom: var(--space-3);
	}
	.banner {
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		margin-bottom: var(--space-4);
		font-size: var(--font-size-sm);
		border: 1px solid var(--border);
		color: var(--text-secondary);
		background: var(--surface-3);
	}
	.banner.error {
		border-color: var(--danger);
		color: var(--danger);
		background: color-mix(in srgb, var(--danger) 14%, transparent);
	}
	.daftar {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
	}
	.daftar li {
		position: relative;
		display: grid;
		gap: 0.15rem;
		padding: var(--space-3) 0;
		border-bottom: 1px solid var(--border);
		padding-right: 5rem;
	}
	.daftar li:last-child {
		border-bottom: 0;
	}
	.judul {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.chip {
		padding: 0.05rem 0.45rem;
		border-radius: var(--radius-sm);
		background: var(--surface-3);
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
	}
	.chip.sumber {
		background: transparent;
		border: 1px solid var(--border);
	}
	.nilai {
		margin: 0;
		font-size: var(--font-size-sm);
	}
	.diterapkan {
		overflow-wrap: anywhere;
	}
	.status {
		position: absolute;
		top: var(--space-3);
		right: 0;
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
	}
	.status.aktif {
		color: var(--success, #2ea043);
	}
	@media (max-width: 640px) {
		.daftar li {
			padding-right: 0;
			padding-bottom: var(--space-6);
		}
		.status {
			top: auto;
			bottom: var(--space-2);
		}
	}
</style>
