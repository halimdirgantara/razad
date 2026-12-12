<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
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
		kind?: string;
		default_value?: string;
		editable: boolean;
		overridden: boolean;
		updated_by?: string;
		updated_at?: string;
	};

	const RUNTIMES = ['node', 'bun', 'php', 'go', 'python', 'ruby', 'container'];

	let daftar = $state<Policy[]>([]);
	let editable = $state(false);
	let memuat = $state(true);
	let error = $state('');
	let sukses = $state('');
	let menyimpan = $state<string>('');

	// Draf per kunci, supaya baris yang belum disimpan tidak mengganggu baris lain.
	let draf = $state<Record<string, string>>({});

	function siapkanDraf(p: Policy) {
		if (draf[p.id] === undefined) draf[p.id] = p.value;
	}

	function runtimeDipilih(p: Policy) {
		return (draf[p.id] ?? p.value).split(',').filter(Boolean);
	}

	function toggleRuntime(p: Policy, nama: string) {
		const kini = new Set(runtimeDipilih(p));
		if (kini.has(nama)) kini.delete(nama);
		else kini.add(nama);
		draf[p.id] = [...kini].join(',');
	}

	async function muat() {
		try {
			const res = await api.get<{ policies: Policy[]; editable: boolean }>('/policies');
			if (res.error) {
				error = res.error.message;
				return;
			}
			daftar = res.data?.policies ?? [];
			editable = res.data?.editable ?? false;
			for (const p of daftar) if (p.editable) siapkanDraf(p);
		} catch {
			error = 'Cannot reach the daemon';
		} finally {
			memuat = false;
		}
	}

	async function simpan(p: Policy) {
		menyimpan = p.id;
		error = '';
		sukses = '';
		try {
			const res = await api.put(`/policies/${p.id}`, { value: draf[p.id] ?? p.value });
			if (res.error) {
				error = res.error.message;
				return;
			}
			sukses = `${p.title} saved.`;
			await muat();
			delete draf[p.id];
			siapkanDraf(daftar.find((x) => x.id === p.id)!);
		} finally {
			menyimpan = '';
		}
	}

	async function reset(p: Policy) {
		menyimpan = p.id;
		error = '';
		sukses = '';
		try {
			const res = await api.delete(`/policies/${p.id}`);
			if (res.error) {
				error = res.error.message;
				return;
			}
			sukses = `${p.title} reset to the default.`;
			await muat();
			draf[p.id] = daftar.find((x) => x.id === p.id)?.value ?? '';
		} finally {
			menyimpan = '';
		}
	}

	onMount(muat);
</script>

<svelte:head><title>Policies — Razad</title></svelte:head>

<h1>Policies</h1>
<p class="text-muted meta pendahuluan">
	The guardrails this daemon enforces. Organization policies can be changed here and are applied by
	the daemon immediately; daemon rows come from configuration and code.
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
	{@const organisasi = daftar.filter((p) => p.editable)}
	{@const daemon = daftar.filter((p) => !p.editable)}

	{#if organisasi.length > 0}
		<Card title="Organization policies">
			<ul class="daftar">
				{#each organisasi as p (p.id)}
					<li class="bisa-edit">
						<div class="judul">
							<strong>{p.title}</strong>
							<span class="chip" class:override={p.overridden}>
								{p.overridden ? 'overridden' : 'default'}
							</span>
							{#if p.updated_by}<span class="text-muted meta">by {p.updated_by.slice(0, 8)}</span>{/if}
						</div>
						<p class="text-muted meta">{p.enforcement}</p>

						<div class="kendali">
							{#if p.kind === 'bool'}
								<label class="pilih">
									<input
										type="checkbox"
										checked={(draf[p.id] ?? p.value) === 'true'}
										onchange={(e) => (draf[p.id] = e.currentTarget.checked ? 'true' : 'false')}
									/>
									{(draf[p.id] ?? p.value) === 'true' ? 'Deploys are paused' : 'Deploys allowed'}
								</label>
							{:else if p.kind === 'int'}
								<label class="pilih">
									<input
										type="number"
										min="0"
										max="50"
										value={draf[p.id] ?? p.value}
										oninput={(e) => (draf[p.id] = e.currentTarget.value)}
									/>
									<span class="text-muted meta">running apps allowed; 0 = no limit</span>
								</label>
							{:else if p.kind === 'runtimes'}
								<div class="runtimes">
									{#each RUNTIMES as r (r)}
										<label class="pilih">
											<input
												type="checkbox"
												checked={runtimeDipilih(p).includes(r)}
												onchange={() => toggleRuntime(p, r)}
											/>
											{r}
										</label>
									{/each}
								</div>
							{/if}

							<div class="aksi">
								<Button
									variant="secondary"
									size="sm"
									disabled={menyimpan === p.id || (draf[p.id] ?? p.value) === p.value}
									onclick={() => simpan(p)}
								>
									{menyimpan === p.id ? 'Saving…' : 'Save'}
								</Button>
								{#if p.overridden}
									<Button variant="ghost" size="sm" disabled={menyimpan === p.id} onclick={() => reset(p)}>
										Reset
									</Button>
								{/if}
							</div>
						</div>
						<p class="text-muted meta kecil">
							In force: <code>{p.value || '—'}</code> · default <code>{p.default_value || '—'}</code>
						</p>
					</li>
				{/each}
			</ul>
		</Card>
	{:else}
		<div class="banner info">
			Sign in with an organization to change its policies. Everything below is enforced by the
			daemon and read-only here.
		</div>
	{/if}

	<Card title={`Daemon guardrails (${daemon.length})`}>
		<ul class="daftar">
			{#each daemon as p (p.id)}
				<li>
					<div class="judul">
						<strong>{p.title}</strong>
						<span class="chip">{p.scope}</span>
						<span class="chip sumber">{p.source}</span>
					</div>
					<p class="nilai">{p.value}</p>
					<p class="text-muted meta diterapkan">{p.enforcement}</p>
				</li>
			{/each}
		</ul>
	</Card>
{/if}

<style>
	h1 {
		margin-bottom: 0.25rem;
	}
	.pendahuluan {
		max-width: 64ch;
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
	.banner.success {
		border-color: var(--success, #2ea043);
		color: var(--success, #2ea043);
		background: color-mix(in srgb, var(--success, #2ea043) 12%, transparent);
	}
	.daftar {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
	}
	.daftar li {
		display: grid;
		gap: 0.15rem;
		padding: var(--space-3) 0;
		border-bottom: 1px solid var(--border);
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
	.chip.override {
		color: var(--text);
		border: 1px solid var(--border);
		background: transparent;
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
	.kendali {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
		margin-top: var(--space-2);
	}
	.pilih {
		display: flex;
		align-items: center;
		gap: 0.4rem;
		font-size: var(--font-size-sm);
	}
	.pilih input[type='number'] {
		width: 5rem;
		padding: 0.35rem 0.45rem;
		border-radius: var(--radius-sm);
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
	}
	.runtimes {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.aksi {
		display: flex;
		gap: var(--space-2);
	}
	.kecil {
		font-size: var(--font-size-xs);
	}
	code {
		background: var(--surface-3);
		padding: 0.05rem 0.3rem;
		border-radius: var(--radius-sm);
	}
</style>
