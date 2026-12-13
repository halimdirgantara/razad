<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
	import { api } from '$lib/api/client';
	import { onMount } from 'svelte';

	type Channel = {
		id: string;
		name: string;
		kind: string;
		url_hint: string;
		events: string[];
		enabled: boolean;
		last_status?: string;
		last_sent_at?: string;
		created_at: string;
	};

	const KINDS = [
		{ value: 'telegram', label: 'Telegram' },
		{ value: 'webhook', label: 'Webhook (JSON)' },
		{ value: 'slack', label: 'Slack' },
		{ value: 'discord', label: 'Discord' }
	];

	const EVENTS = [
		{ value: 'job_failed', label: 'Background job fails' },
		{ value: 'deploy_failed', label: 'A deployment fails' },
		{ value: 'disk_warning', label: 'Disk usage crosses a threshold' }
	];

	const EVENT_LABEL: Record<string, string> = {
		job_failed: 'job failed',
		deploy_failed: 'deploy failed',
		disk_warning: 'disk warning'
	};

	let daftar = $state<Channel[]>([]);
	let memuat = $state(true);
	let error = $state('');
	let sukses = $state('');
	let sibukId = $state('');
	let menyimpan = $state(false);

	let nama = $state('');
	let kind = $state('telegram');
	let url = $state('');
	let token = $state('');
	let chatId = $state('');
	let events = $state<string[]>(['job_failed']);

	function toggleEvent(value: string) {
		events = events.includes(value) ? events.filter((e) => e !== value) : [...events, value];
	}

	function waktu(nilai?: string) {
		if (!nilai) return 'never';
		const d = new Date(nilai);
		if (Number.isNaN(d.getTime())) return 'never';
		return d.toLocaleString('en-GB', {
			day: '2-digit',
			month: 'short',
			hour: '2-digit',
			minute: '2-digit'
		});
	}

	function statusSehat(ch: Channel) {
		return ch.last_status?.startsWith('2') ?? false;
	}

	async function muat() {
		memuat = true;
		try {
			const res = await api.get<Channel[]>('/notifications');
			if (res.data) {
				daftar = res.data;
				error = '';
			} else {
				error = res.error?.message ?? 'Failed to load channels';
			}
		} catch {
			error = 'Cannot reach daemon';
		} finally {
			memuat = false;
		}
	}

	async function tambah() {
		menyimpan = true;
		error = '';
		sukses = '';
		try {
			const res = await api.post<Channel>('/notifications', {
				name: nama.trim(),
				kind,
				...(kind === 'telegram'
					? { token: token.trim(), chat_id: chatId.trim() }
					: { url: url.trim() }),
				events
			});
			if (!res.data) {
				error = res.error?.message ?? 'Could not add the channel';
				return;
			}
			daftar = [...daftar, res.data];
			sukses = `${res.data.name} ditambahkan. Kirim tes untuk memastikan tersambung.`;
			nama = '';
			url = '';
			token = '';
			chatId = '';
		} finally {
			menyimpan = false;
		}
	}

	async function tes(ch: Channel) {
		sibukId = ch.id;
		error = '';
		sukses = '';
		try {
			const res = await api.post(`/notifications/${ch.id}/test`);
			if (res.error) {
				error = `${ch.name}: ${res.error.message}`;
			} else {
				sukses = `Tes terkirim ke ${ch.name}.`;
			}
			await muat();
		} finally {
			sibukId = '';
		}
	}

	async function ubahAktif(ch: Channel) {
		sibukId = ch.id;
		try {
			const res = await api.patch(`/notifications/${ch.id}`, { enabled: !ch.enabled });
			if (res.error) {
				error = res.error.message;
				return;
			}
			await muat();
			sukses = `${ch.name} ${ch.enabled ? 'dijeda' : 'diaktifkan'}.`;
		} finally {
			sibukId = '';
		}
	}

	async function hapus(ch: Channel) {
		if (!confirm(`Delete channel ${ch.name}?`)) return;
		sibukId = ch.id;
		try {
			const res = await api.delete(`/notifications/${ch.id}`);
			if (res.error) {
				error = res.error.message;
				return;
			}
			daftar = daftar.filter((x) => x.id !== ch.id);
			sukses = `${ch.name} dihapus.`;
		} finally {
			sibukId = '';
		}
	}

	onMount(muat);
</script>

<svelte:head>
	<title>Notifications · Razad</title>
</svelte:head>

<h1>Notifications</h1>
<p class="text-muted lead">
	Outbound alerts for things that went wrong. Telegram is the default: add a bot token and chat
	ID once, and subscribed events arrive as bot messages. Webhooks, Slack, and Discord are still
	available. Tokens and URLs are stored encrypted and never shown again.
</p>

{#if error}
	<div class="banner error">{error}</div>
{/if}
{#if sukses}
	<div class="banner success">{sukses}</div>
{/if}

<div class="grid">
	<Card title="Channels">
		{#if memuat}
			<p class="text-muted">Loading…</p>
		{:else if daftar.length === 0}
			<div class="empty">
				<p class="empty-title">No channels yet</p>
				<p class="text-muted meta">Add one on the right; a test message is one click away.</p>
			</div>
		{:else}
			<ul class="daftar">
				{#each daftar as ch (ch.id)}
					<li class:nonaktif={!ch.enabled}>
						<div class="kepala">
							<div>
								<span class="nama">{ch.name}</span>
								<span class="text-muted meta">{ch.url_hint}</span>
							</div>
							<span class="badge" class:mati={!ch.enabled}>
								{ch.enabled ? 'Active' : 'Paused'}
							</span>
						</div>
						<div class="detail text-muted meta">
							{KINDS.find((k) => k.value === ch.kind)?.label ?? ch.kind} ·
							{ch.events.map((e) => EVENT_LABEL[e] ?? e).join(' + ')} · last delivery
							<span class:gagal={ch.last_status && !statusSehat(ch)}>
								{ch.last_status ? `${ch.last_status} (${waktu(ch.last_sent_at)})` : 'never'}
							</span>
						</div>
						<div class="aksi">
							<Button variant="secondary" size="sm" disabled={sibukId === ch.id} onclick={() => tes(ch)}>
								Send test
							</Button>
							<Button variant="ghost" size="sm" disabled={sibukId === ch.id} onclick={() => ubahAktif(ch)}>
								{ch.enabled ? 'Pause' : 'Resume'}
							</Button>
							<Button variant="danger" size="sm" disabled={sibukId === ch.id} onclick={() => hapus(ch)}>
								Delete
							</Button>
						</div>
					</li>
				{/each}
			</ul>
		{/if}
	</Card>

	<Card title="Add a channel">
		<form
			class="form"
			onsubmit={(e) => {
				e.preventDefault();
				tambah();
			}}
		>
			<label>
				<span>Name</span>
				<input bind:value={nama} placeholder="Ops Slack" />
			</label>
			<label>
				<span>Type</span>
				<select bind:value={kind}>
					{#each KINDS as k}
						<option value={k.value}>{k.label}</option>
					{/each}
				</select>
			</label>
			{#if kind === 'telegram'}
				<label class="penuh">
					<span>Bot token</span>
					<input
						type="password"
						bind:value={token}
						placeholder="123456789:AA…"
						autocomplete="off"
					/>
				</label>
				<label class="penuh">
					<span>Chat ID</span>
					<input bind:value={chatId} placeholder="-1001234567890 or @channel" />
				</label>
			{:else}
				<label class="penuh">
					<span>Webhook URL</span>
					<input bind:value={url} placeholder="https://hooks.slack.com/services/…" />
				</label>
			{/if}
			<label class="penuh">
				<span>Send when</span>
				<div class="pilihan">
					{#each EVENTS as e}
						<label class="centang">
							<input
								type="checkbox"
								checked={events.includes(e.value)}
								onchange={() => toggleEvent(e.value)}
							/>
							<span>{e.label}</span>
						</label>
					{/each}
				</div>
			</label>
			<div class="aksi">
				<Button
					type="submit"
					variant="primary"
					disabled={menyimpan ||
						!nama.trim() ||
						(kind === 'telegram' ? !token.trim() || !chatId.trim() : !url.trim()) ||
						events.length === 0}
				>
					{menyimpan ? 'Saving…' : 'Add channel'}
				</Button>
			</div>
		</form>
	</Card>
</div>

<style>
	h1 {
		margin-bottom: var(--space-4);
	}
	.lead {
		max-width: 70ch;
		margin-bottom: var(--space-4);
	}
	.grid {
		display: grid;
		grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr);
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
	.daftar {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: var(--space-3);
	}
	.daftar li {
		border: 1px solid var(--border);
		border-radius: var(--radius-md);
		padding: var(--space-3);
	}
	.daftar li.nonaktif {
		opacity: 0.7;
	}
	.kepala {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: var(--space-2);
	}
	.nama {
		display: block;
		font-weight: var(--font-weight-medium);
	}
	.detail {
		margin-top: 0.35rem;
	}
	.aksi {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin-top: var(--space-3);
	}
	.badge {
		padding: 0.25rem 0.5rem;
		border-radius: var(--radius-sm);
		background: var(--surface-3);
		color: var(--success, #2ea043);
		font-size: var(--font-size-xs);
		white-space: nowrap;
	}
	.badge.mati {
		color: var(--text-secondary);
	}
	.gagal {
		color: var(--danger);
	}
	.form {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: var(--space-3);
	}
	label {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}
	label.penuh {
		grid-column: 1 / -1;
	}
	label span {
		font-size: var(--font-size-sm);
		color: var(--text-secondary);
	}
	.pilihan {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		padding: 0.5rem 0;
	}
	label.centang {
		flex-direction: row;
		align-items: center;
		gap: 0.5rem;
	}
	label.centang input {
		width: auto;
		accent-color: var(--accent, #1f9d8f);
	}
	label.centang span {
		color: var(--text);
	}
	input,
	select {
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
	}
	.empty {
		padding: var(--space-10) var(--space-4);
		text-align: center;
	}
	.empty-title {
		font-weight: var(--font-weight-medium);
	}
	@media (max-width: 1000px) {
		.grid,
		.form {
			grid-template-columns: 1fr;
		}
	}
</style>
