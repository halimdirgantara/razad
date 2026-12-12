<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
	import { api } from '$lib/api/client';
	import { onMount, onDestroy } from 'svelte';

	type Services = {
		daemon: {
			version: string;
			mode: string;
			runner: string;
			uptime_seconds: number;
			goroutines: number;
		};
		scheduler: {
			tick_seconds: number;
			total?: number;
			enabled?: number;
			next_due_at?: string | null;
			last_run_at?: string | null;
		};
		log_streams: { active: number };
		websocket: { clients: number };
		notifications: { channels: number; enabled: number };
	};

	let data = $state<Services | null>(null);
	let memuat = $state(true);
	let error = $state('');
	let diperbarui = $state('');
	let timer: ReturnType<typeof setInterval> | null = null;

	function durasi(detik: number) {
		if (detik <= 0) return '0m';
		const hari = Math.floor(detik / 86400);
		const jam = Math.floor((detik % 86400) / 3600);
		const menit = Math.floor((detik % 3600) / 60);
		if (hari > 0) return `${hari}d ${jam}h`;
		if (jam > 0) return `${jam}h ${menit}m`;
		return `${menit}m`;
	}

	function waktu(iso?: string | null) {
		if (!iso) return '—';
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return '—';
		return d.toLocaleString('en-GB', {
			day: '2-digit',
			month: 'short',
			hour: '2-digit',
			minute: '2-digit'
		});
	}

	async function muat() {
		try {
			const res = await api.get<Services>('/system/services');
			if (res.error) {
				error = res.error.message;
				return;
			}
			data = res.data ?? null;
			error = '';
			diperbarui = new Date().toLocaleTimeString('en-GB', { hour12: false });
		} catch {
			error = 'Cannot reach the daemon';
		} finally {
			memuat = false;
		}
	}

	onMount(() => {
		muat();
		timer = setInterval(muat, 15000);
	});

	onDestroy(() => {
		if (timer !== null) clearInterval(timer);
	});
</script>

<svelte:head><title>Services — Razad</title></svelte:head>

<div class="kepala">
	<div>
		<h1>Services</h1>
		<p class="text-muted meta">
			The workers this daemon runs: the job scheduler, log tailers, the WebSocket hub, and
			notification delivery. Refreshed every 15 seconds.
		</p>
	</div>
	<Button variant="secondary" size="sm" onclick={muat}>Refresh</Button>
</div>

{#if error}
	<div class="banner error">{error}</div>
{/if}

{#if memuat}
	<p class="text-muted">Loading…</p>
{:else if data}
	<div class="grid">
		<Card title="Daemon">
			<p class="angka">{durasi(data.daemon.uptime_seconds)} <span class="text-muted meta">uptime</span></p>
			<dl class="info">
				<div><dt>Version</dt><dd>{data.daemon.version}</dd></div>
				<div><dt>Mode</dt><dd>{data.daemon.mode}</dd></div>
				<div><dt>Process runner</dt><dd>{data.daemon.runner}</dd></div>
				<div><dt>Goroutines</dt><dd>{data.daemon.goroutines}</dd></div>
			</dl>
		</Card>

		<Card title="Job scheduler">
			{#snippet actions()}
				<a class="tautan" href="/jobs">Open Jobs</a>
			{/snippet}
			<p class="angka">
				{data.scheduler.enabled ?? 0}{' '}<span class="text-muted meta">of {data.scheduler.total ?? 0} schedules enabled</span>
			</p>
			<dl class="info">
				<div><dt>Tick</dt><dd>{data.scheduler.tick_seconds}s</dd></div>
				<div><dt>Next due</dt><dd>{waktu(data.scheduler.next_due_at)}</dd></div>
				<div><dt>Last run</dt><dd>{waktu(data.scheduler.last_run_at)}</dd></div>
			</dl>
		</Card>

		<Card title="Log tailers">
			<p class="angka">{data.log_streams.active}{' '}<span class="text-muted meta">apps streaming</span></p>
			<p class="text-muted meta">
				One tailer per running app feeds the live log panel on the application page.
			</p>
		</Card>

		<Card title="WebSocket hub">
			<p class="angka">{data.websocket.clients}{' '}<span class="text-muted meta">clients connected</span></p>
			<p class="text-muted meta">
				Browsers connected for live logs; the handshake rejects foreign origins.
			</p>
		</Card>

		<Card title="Notifications">
			{#snippet actions()}
				<a class="tautan" href="/notifications">Open Notifications</a>
			{/snippet}
			<p class="angka">
				{data.notifications.enabled}{' '}<span class="text-muted meta">of {data.notifications.channels} channels enabled</span>
			</p>
			<p class="text-muted meta">
				Delivery runs in its own goroutine, so a slow receiver never delays the scheduler.
			</p>
		</Card>
	</div>

	<p class="text-muted meta kaki">
		Last refreshed {diperbarui}. Application processes are listed under Applications, not here.
	</p>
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
		margin-bottom: var(--space-3);
		font-size: var(--font-size-sm);
		border: 1px solid var(--danger);
		color: var(--danger);
		background: color-mix(in srgb, var(--danger) 14%, transparent);
	}
	.grid {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: var(--space-4);
		align-items: start;
	}
	.angka {
		margin: 0 0 var(--space-3);
		font-size: var(--font-size-xl);
		font-weight: var(--font-weight-medium);
	}
	.info {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: var(--space-3);
		margin: 0;
	}
	.info dt {
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
		margin-bottom: 0.2rem;
	}
	.info dd {
		margin: 0;
		word-break: break-word;
	}
	.tautan {
		font-size: var(--font-size-xs);
		color: var(--text-secondary);
	}
	.kaki {
		margin-top: var(--space-3);
	}
	@media (max-width: 860px) {
		.grid {
			grid-template-columns: 1fr;
		}
		.info {
			grid-template-columns: 1fr;
		}
	}
</style>
