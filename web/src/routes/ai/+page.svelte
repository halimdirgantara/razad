<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
	import { api } from '$lib/api/client';
	import { onMount } from 'svelte';

	type Preset = {
		id: string;
		label: string;
		kind: string;
		base_url: string;
		models: string[] | null;
		key_url: string;
		note: string;
		keyless: boolean;
		custom: boolean;
	};

	type ToolSpec = { name: string; description: string };
	type ToolTrace = { name: string; args: string; result: string; error: boolean };
	type Settings = {
		provider: string;
		base_url: string;
		model: string;
		enabled: boolean;
		has_key: boolean;
		updated_at?: string;
	};
	type PendingAction = {
		id: string;
		tool: string;
		summary: string;
		expires_at: string;
	};
	type Pesan = {
		role: 'user' | 'assistant';
		text: string;
		tools?: ToolTrace[];
		pending?: PendingAction | null;
		pendingBusy?: boolean;
	};

	let presets = $state<Preset[]>([]);
	let tools = $state<ToolSpec[]>([]);
	let notes = $state<string[]>([]);
	let cfg = $state<{ configured: boolean; settings?: Settings } | null>(null);
	let memuat = $state(true);
	let error = $state('');
	let info = $state('');

	// Form setup
	let provider = $state('openai');
	let baseUrl = $state('');
	let model = $state('');
	let apiKey = $state('');
	let enabled = $state(true);
	let menyimpan = $state(false);
	let menguji = $state(false);
	let ubah = $state(false);

	// Chat
	let pesan = $state<Pesan[]>([]);
	let tanya = $state('');
	let mengirim = $state(false);

	const terpilih = $derived(presets.find((p) => p.id === provider) ?? null);

	function pilih(p: Preset) {
		provider = p.id;
		baseUrl = p.base_url;
		model = p.models && p.models.length > 0 ? p.models[0] : '';
	}

	async function muat() {
		memuat = true;
		try {
			const [capRes, cfgRes, histRes] = await Promise.all([
				api.get<{ presets: Preset[]; tools: ToolSpec[]; safety_notes: string[] }>('/ai'),
				api.get<{ configured: boolean; settings?: Settings }>('/ai/settings'),
				api.get<{ messages: { role: 'user' | 'assistant'; text: string; tools?: ToolTrace[] }[] }>('/ai/history')
			]);
			if (histRes.data?.messages) {
				pesan = histRes.data.messages.map((m) => ({
					role: m.role,
					text: m.text,
					tools: m.tools ?? []
				}));
			}
			if (capRes.data) {
				presets = capRes.data.presets ?? [];
				tools = capRes.data.tools ?? [];
				notes = capRes.data.safety_notes ?? [];
			}
			cfg = cfgRes.data ?? { configured: false };
			if (cfg.settings) {
				provider = cfg.settings.provider;
				baseUrl = cfg.settings.base_url;
				model = cfg.settings.model;
				enabled = cfg.settings.enabled;
			} else if (presets.length > 0) {
				pilih(presets[0]);
			}
		} catch {
			error = 'Cannot reach the daemon';
		} finally {
			memuat = false;
		}
	}

	async function simpan() {
		menyimpan = true;
		error = '';
		info = '';
		try {
			const res = await api.put<{ configured: boolean; settings?: Settings }>('/ai/settings', {
				provider,
				base_url: baseUrl,
				model,
				api_key: apiKey,
				enabled
			});
			if (res.error) {
				error = res.error.message;
				return;
			}
			cfg = res.data ?? { configured: false };
			apiKey = '';
			ubah = false;
			info = 'Saved. Run Test connection to check the key.';
		} catch {
			error = 'Cannot reach the daemon';
		} finally {
			menyimpan = false;
		}
	}

	async function uji() {
		menguji = true;
		error = '';
		info = '';
		try {
			const res = await api.post<{ status: string; reply: string; provider: string; model: string }>(
				'/ai/test',
				{}
			);
			if (res.error) {
				error = res.error.message;
				return;
			}
			info = `Connected to ${res.data?.provider} · ${res.data?.model} — replied "${res.data?.reply ?? ''}".`;
		} catch {
			error = 'Cannot reach the daemon';
		} finally {
			menguji = false;
		}
	}

	async function hapus() {
		if (!confirm('Remove the provider and its stored API key?')) return;
		const res = await api.delete('/ai/settings');
		if (res.error) {
			error = res.error.message;
			return;
		}
		cfg = { configured: false };
		apiKey = '';
		info = 'Provider removed.';
	}

	async function kirim() {
		const isi = tanya.trim();
		if (!isi || mengirim) return;
		pesan = [...pesan, { role: 'user', text: isi }, { role: 'assistant', text: 'Thinking…', tools: [] }];
		const idx = pesan.length - 1;
		tanya = '';
		mengirim = true;
		error = '';
		try {
			const token = localStorage.getItem('razad_token');
			const res = await fetch('/api/v1/ai/chat/stream', {
				method: 'POST',
				headers: {
					'Content-Type': 'application/json',
					...(token ? { Authorization: `Bearer ${token}` } : {})
				},
				body: JSON.stringify({ message: isi })
			});
			if (!res.ok || !res.body) {
				let pesanGalat = 'The assistant could not answer.';
				try {
					const body = await res.json();
					pesanGalat = body?.error?.message ?? pesanGalat;
				} catch {
					// keep the generic message
				}
				error = pesanGalat;
				ubahPesan(idx, { text: 'I could not answer: ' + pesanGalat });
				return;
			}

			const reader = res.body.getReader();
			const decoder = new TextDecoder();
			let buffer = '';
			for (;;) {
				const { value, done } = await reader.read();
				if (done) break;
				buffer += decoder.decode(value, { stream: true });
				let batas = buffer.indexOf('\n\n');
				while (batas >= 0) {
					const blok = buffer.slice(0, batas);
					buffer = buffer.slice(batas + 2);
					batas = buffer.indexOf('\n\n');
					const even = blok.split('\n').find((l) => l.startsWith('event: '))?.slice(7) ?? 'message';
					const data = blok.split('\n').find((l) => l.startsWith('data: '))?.slice(6) ?? '';
					let isiData: any = null;
					try {
						isiData = JSON.parse(data);
					} catch {
						continue;
					}
					if (even === 'tool') {
						ubahPesan(idx, {
							text: `Running ${isiData.name}…`,
							tools: [...(pesan[idx].tools ?? []), { name: isiData.name, args: isiData.args ?? '', result: '', error: false }]
						});
					} else if (even === 'tool_result') {
						const lama = [...(pesan[idx].tools ?? [])];
						const pos = lama.findIndex((t) => t.name === isiData.name && !t.result);
						if (pos >= 0) lama[pos] = isiData;
						else lama.push(isiData);
						ubahPesan(idx, { tools: lama });
					} else if (even === 'done') {
						ubahPesan(idx, {
							text: isiData.reply ?? '(empty reply)',
							tools: isiData.tools ?? [],
							pending: isiData.pending ?? null
						});
					} else if (even === 'error') {
						error = isiData.message ?? 'The assistant failed.';
						ubahPesan(idx, { text: 'I could not answer: ' + error });
					}
				}
			}
			if (pesan[idx].text === 'Thinking…') {
				ubahPesan(idx, { text: '(no reply)' });
			}
		} catch {
			error = 'Cannot reach the daemon';
			ubahPesan(idx, { text: 'I could not answer: ' + error });
		} finally {
			mengirim = false;
		}
	}

	async function hapusRiwayat() {
		if (!confirm('Clear this conversation history?')) return;
		const res = await api.delete('/ai/history');
		if (res.error) {
			error = res.error.message;
			return;
		}
		pesan = [];
	}

	function ubahPesan(i: number, patch: Partial<Pesan>) {
		pesan = pesan.map((p, idx) => (idx === i ? { ...p, ...patch } : p));
	}

	function waktuKedaluwarsa(iso: string) {
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return 'in a few minutes';
		return 'until ' + d.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
	}

	async function konfirmasi(i: number, m: Pesan) {
		if (!m.pending || m.pendingBusy) return;
		const act = m.pending;
		ubahPesan(i, { pendingBusy: true });
		const res = await api.post<{ ok: boolean; result: string }>(`/ai/actions/${act.id}/confirm`, {});
		if (res.error) {
			ubahPesan(i, {
				pending: null,
				pendingBusy: false,
				text: m.text + `\n\n${act.summary} failed: ${res.error.message}`
			});
			return;
		}
		ubahPesan(i, {
			pending: null,
			pendingBusy: false,
			text: m.text + `\n\nConfirmed. ${res.data?.result ?? 'Done.'}`
		});
	}

	async function batalkan(i: number, m: Pesan) {
		if (!m.pending || m.pendingBusy) return;
		const act = m.pending;
		ubahPesan(i, { pendingBusy: true });
		const res = await api.post<{ ok: boolean }>(`/ai/actions/${act.id}/cancel`, {});
		if (res.error) {
			ubahPesan(i, { pendingBusy: false });
			error = res.error.message;
			return;
		}
		ubahPesan(i, {
			pending: null,
			pendingBusy: false,
			text: m.text + `\n\n${act.summary} was cancelled. Nothing ran.`
		});
	}

	function labelProvider(id: string) {
		return presets.find((p) => p.id === id)?.label ?? id;
	}

	onMount(muat);
</script>

<svelte:head><title>Assistant — Razad</title></svelte:head>

<div class="kepala">
	<div>
		<h1>Assistant</h1>
		<p class="text-muted meta">
			Bring your own key. The assistant reads your apps, logs, deployments, and jobs, and can
			restart or deploy when you ask — all with your permissions.
		</p>
	</div>
	{#if cfg?.settings}
		<Button variant="secondary" size="sm" onclick={() => (ubah = !ubah)}>
			{ubah ? 'Close settings' : 'Provider settings'}
		</Button>
	{/if}
</div>

{#if error}
	<div class="banner error">{error}</div>
{/if}
{#if info}
	<div class="banner success">{info}</div>
{/if}

{#if memuat}
	<p class="text-muted">Loading…</p>
{:else}
	{#if !cfg?.configured || ubah}
		<Card title="1. Pick a provider">
			<div class="penyedia">
				{#each presets as p (p.id)}
					<button
						type="button"
						class="opsi"
						class:aktif={provider === p.id}
						onclick={() => pilih(p)}
					>
						<span class="nama">{p.label}</span>
						{#if p.keyless}<span class="chip">no key</span>{/if}
						{#if p.custom}<span class="chip">custom</span>{/if}
					</button>
				{/each}
			</div>

			{#if terpilih}
				<p class="text-muted meta catatan">{terpilih.note}</p>
			{/if}

			<div class="form">
				<label>
					<span>API key</span>
					<input
						type="password"
						bind:value={apiKey}
						autocomplete="off"
						placeholder={cfg?.settings?.has_key ? 'stored — paste a new key to replace it' : 'paste the key from your provider'}
					/>
					{#if terpilih?.key_url}
						<a class="tautan" href={terpilih.key_url} target="_blank" rel="noreferrer">
							Get a key from {terpilih.label} ↗
						</a>
					{:else}
						<span class="text-muted meta">Not needed for a local endpoint.</span>
					{/if}
				</label>

				<div class="dua">
					<label>
						<span>Model</span>
						<input bind:value={model} list="model-tersedia" placeholder="model name" />
						<datalist id="model-tersedia">
							{#each terpilih?.models ?? [] as m (m)}
								<option value={m}></option>
							{/each}
						</datalist>
					</label>
					<label>
						<span>Base URL</span>
						<input bind:value={baseUrl} placeholder="https://…/v1" />
					</label>
				</div>

				<label class="cek">
					<input type="checkbox" bind:checked={enabled} />
					Enabled
				</label>

				<div class="aksi">
					<Button onclick={simpan} disabled={menyimpan}>
						{menyimpan ? 'Saving…' : 'Save provider'}
					</Button>
					{#if cfg?.settings}
						<Button variant="secondary" onclick={uji} disabled={menguji}>
							{menguji ? 'Testing…' : 'Test connection'}
						</Button>
						<Button variant="ghost" onclick={hapus}>Remove</Button>
					{/if}
				</div>
			</div>
		</Card>
	{/if}

	{#if cfg?.configured}
		{@const s = cfg.settings!}
		{#if !ubah}
			<Card title="2. Your provider">
				<div class="status">
					<div>
						<p class="label">Provider</p>
						<p class="nilai">{labelProvider(s.provider)} <span class="text-muted meta">· {s.model}</span></p>
					</div>
					<div>
						<p class="label">API key</p>
						<p class="nilai">{s.has_key ? 'Stored and encrypted' : 'None (local endpoint)'}</p>
					</div>
					<div>
						<p class="label">Status</p>
						<p class="nilai">{s.enabled ? 'Enabled' : 'Turned off'}</p>
					</div>
				</div>
				<div class="aksi">
					<Button variant="secondary" onclick={uji} disabled={menguji}>
						{menguji ? 'Testing…' : 'Test connection'}
					</Button>
				</div>
			</Card>
		{/if}

		<Card title="3. Ask the assistant">
			{#if pesan.length > 0}
				<div class="aksi" style="justify-content: flex-end; margin-bottom: 0.5rem;">
					<Button variant="ghost" size="sm" onclick={hapusRiwayat}>Clear history</Button>
				</div>
			{/if}
			<div class="obrolan">
				{#if pesan.length === 0}
					<div class="kosong">
						<p class="judul-kosong">What do you want to know?</p>
						<div class="saran">
							{#each ['Which app is failing?', 'Show the last 50 log lines of my main app', 'Run the backup job now'] as saran}
								<button type="button" class="saran-tombol" onclick={() => (tanya = saran)}>{saran}</button>
							{/each}
						</div>
					</div>
				{/if}

				{#each pesan as m, i (i)}
					<div class="balon {m.role}">
						<p class="isi-pesan">{m.text}</p>
						{#if m.pending}
							<div class="konfirmasi">
								<p class="konfirmasi-judul">Approval needed</p>
								<p class="konfirmasi-aksi">{m.pending.summary}</p>
								<p class="konfirmasi-catatan">
									Nothing has run yet. This request waits {waktuKedaluwarsa(m.pending.expires_at)}.
								</p>
								<div class="konfirmasi-tombol">
									<Button
										variant="primary"
										size="sm"
										disabled={m.pendingBusy}
										onclick={() => konfirmasi(i, m)}
									>
										{m.pendingBusy ? 'Working…' : 'Confirm'}
									</Button>
									<Button
										variant="ghost"
										size="sm"
										disabled={m.pendingBusy}
										onclick={() => batalkan(i, m)}
									>
										Cancel
									</Button>
								</div>
							</div>
						{/if}
						{#if m.tools && m.tools.length > 0}
							<div class="alat">
								{#each m.tools as t (t.name + i)}
									<details class:gagal={t.error}>
										<summary>{t.error ? '✗' : '✓'} {t.name}</summary>
										<pre>{t.result}</pre>
									</details>
								{/each}
							</div>
						{/if}
					</div>
				{/each}
			</div>

			<form class="kirim" onsubmit={(e) => { e.preventDefault(); kirim(); }}>
				<textarea
					bind:value={tanya}
					rows="2"
					placeholder="Ask about an app, a deployment, or a job…"
					onkeydown={(e) => {
						if (e.key === 'Enter' && !e.shiftKey) {
							e.preventDefault();
							kirim();
						}
					}}
				></textarea>
				<Button type="submit" disabled={mengirim || !tanya.trim()}>Send</Button>
			</form>
			<p class="text-muted meta kaki">
				The assistant can use {tools.length} tools: {tools.map((t) => t.name).join(', ')}. It can
				create and edit apps, but cannot run shell commands. Deploy, restart, stop, delete, and jobs
				wait for your confirmation; jobs and backups are operator-only.
			</p>
		</Card>
	{:else if !ubah}
		<div class="banner info">Set up a provider above, then the chat box appears here.</div>
	{/if}

	{#if notes.length > 0}
		<Card title="What it can and cannot do">
			<ul class="catatan-aman">
				{#each notes as n}
					<li>{n}</li>
				{/each}
			</ul>
		</Card>
	{/if}
{/if}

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
	.penyedia {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(10rem, 1fr));
		gap: var(--space-2);
		margin-bottom: var(--space-3);
	}
	.opsi {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2);
		padding: 0.55rem 0.7rem;
		border-radius: var(--radius-sm);
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
		cursor: pointer;
		font: inherit;
		text-align: left;
	}
	.opsi.aktif {
		border-color: var(--text);
		background: var(--surface-3);
	}
	.nama {
		font-size: var(--font-size-sm);
	}
	.chip {
		padding: 0.05rem 0.4rem;
		border-radius: var(--radius-sm);
		background: var(--surface-3);
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
		white-space: nowrap;
	}
	.catatan {
		margin-bottom: var(--space-3);
		max-width: 70ch;
	}
	.form {
		display: grid;
		gap: var(--space-3);
		max-width: 40rem;
	}
	label {
		display: grid;
		gap: 0.3rem;
		font-size: var(--font-size-sm);
	}
	label > span {
		color: var(--text-secondary);
		font-size: var(--font-size-xs);
	}
	input[type='password'],
	input:not([type]) {
		width: 100%;
		padding: 0.55rem 0.65rem;
		border-radius: var(--radius-sm);
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
		font: inherit;
	}
	.dua {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: var(--space-3);
	}
	.cek {
		display: flex;
		align-items: center;
		gap: 0.4rem;
	}
	.tautan {
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
	}
	.aksi {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin-top: var(--space-2);
	}
	.status {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: var(--space-3);
		margin-bottom: var(--space-3);
	}
	.label {
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
		margin-bottom: 0.15rem;
	}
	.nilai {
		margin: 0;
		font-size: var(--font-size-sm);
	}
	.obrolan {
		display: grid;
		gap: var(--space-3);
		margin-bottom: var(--space-3);
	}
	.kosong {
		padding: var(--space-6) 0 var(--space-3);
	}
	.judul-kosong {
		font-weight: var(--font-weight-medium);
		margin-bottom: var(--space-2);
	}
	.saran {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.saran-tombol {
		padding: 0.35rem 0.6rem;
		border-radius: var(--radius-sm);
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text-secondary);
		font-size: var(--font-size-xs);
		cursor: pointer;
	}
	.balon {
		max-width: 90%;
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-md);
		border: 1px solid var(--border);
	}
	.balon.user {
		justify-self: end;
		background: var(--surface-3);
	}
	.balon.assistant {
		justify-self: start;
		background: var(--surface);
	}
	.isi-pesan {
		margin: 0;
		white-space: pre-wrap;
		font-size: var(--font-size-sm);
	}
	.alat {
		display: grid;
		gap: 0.3rem;
		margin-top: var(--space-2);
	}
	.alat details {
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
	}
	.alat summary {
		cursor: pointer;
	}
	.alat pre {
		margin: 0.3rem 0 0;
		padding: var(--space-2);
		background: var(--surface-3);
		border-radius: var(--radius-sm);
		overflow: auto;
		max-height: 14rem;
		font-size: var(--font-size-xs);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}
	.alat .gagal summary {
		color: var(--danger);
	}
	.kirim {
		display: flex;
		gap: var(--space-2);
		align-items: flex-end;
	}
	.kirim textarea {
		flex: 1;
		padding: 0.55rem 0.65rem;
		border-radius: var(--radius-sm);
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
		font: inherit;
		resize: vertical;
	}
	.kaki {
		margin-top: var(--space-2);
	}
	.catatan-aman {
		margin: 0;
		padding-left: 1.2rem;
		display: grid;
		gap: 0.3rem;
		font-size: var(--font-size-sm);
		color: var(--text-secondary);
	}
	.konfirmasi {
		margin-top: var(--space-3);
		padding: var(--space-3);
		border: 1px solid color-mix(in srgb, var(--warning, #d29922) 45%, var(--border));
		background: color-mix(in srgb, var(--warning, #d29922) 10%, transparent);
		border-radius: var(--radius-sm);
	}
	.konfirmasi-judul {
		margin: 0;
		font-size: var(--font-size-xs);
		text-transform: uppercase;
		letter-spacing: 0.05em;
		color: var(--warning, #d29922);
	}
	.konfirmasi-aksi {
		margin: 0.25rem 0 0;
		font-weight: var(--font-weight-medium);
	}
	.konfirmasi-catatan {
		margin: 0.25rem 0 var(--space-3);
		font-size: var(--font-size-xs);
		color: var(--text-muted);
	}
	.konfirmasi-tombol {
		display: flex;
		gap: var(--space-2);
		flex-wrap: wrap;
	}
	@media (max-width: 720px) {
		.dua,
		.status {
			grid-template-columns: 1fr;
		}
		.kirim {
			flex-direction: column;
			align-items: stretch;
		}
		.balon {
			max-width: 100%;
		}
	}
</style>
