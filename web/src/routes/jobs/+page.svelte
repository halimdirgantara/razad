<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
	import { api } from '$lib/api/client';
	import { onMount } from 'svelte';

	type Job = {
		id: string;
		name: string;
		kind: string;
		interval_seconds: number;
		enabled: boolean;
		last_run_at?: string;
		next_run_at: string;
		created_at: string;
	};

	type Run = {
		id: string;
		job_id: string;
		status: string;
		started_at: string;
		finished_at?: string;
		output?: string;
		error?: string;
	};

	const KINDS: Record<string, { label: string; hint: string }> = {
		log_retention: {
			label: 'Log retention',
			hint: 'Deletes log files older than 14 days under the data directory.'
		},
		certificate_check: {
			label: 'Certificate check',
			hint: 'Reports certificates expiring within 30 days. It does not renew by itself.'
		}
	};

	const INTERVALS = [
		{ value: 3600, label: 'Every hour' },
		{ value: 6 * 3600, label: 'Every 6 hours' },
		{ value: 24 * 3600, label: 'Every day' },
		{ value: 7 * 24 * 3600, label: 'Every week' }
	];

	let jobs = $state<Job[]>([]);
	let loading = $state(true);
	let error = $state('');
	let success = $state('');
	let busyId = $state('');

	let riwayatBuka = $state<Record<string, boolean>>({});
	let riwayat = $state<Record<string, Run[]>>({});
	let riwayatMuat = $state<Record<string, boolean>>({});

	let namaBaru = $state('');
	let kindBaru = $state('log_retention');
	let intervalBaru = $state(24 * 3600);
	let menyimpan = $state(false);

	// Satu jadwal per jenis: kind yang sudah dipakai tidak ditawarkan lagi.
	let kindTersedia = $derived(
		Object.entries(KINDS).filter(([kind]) => !jobs.some((j) => j.kind === kind))
	);

	$effect(() => {
		if (kindTersedia.length > 0 && !kindTersedia.some(([kind]) => kind === kindBaru)) {
			kindBaru = kindTersedia[0][0];
		}
	});

	function labelKind(kind: string) {
		return KINDS[kind]?.label ?? kind;
	}

	function formatWaktu(nilai?: string) {
		if (!nilai) return '—';
		const d = new Date(nilai);
		if (Number.isNaN(d.getTime())) return '—';
		return d.toLocaleString('en-GB', {
			day: '2-digit',
			month: 'short',
			hour: '2-digit',
			minute: '2-digit'
		});
	}

	function formatInterval(detik: number) {
		if (detik % 86400 === 0) return `${detik / 86400} day(s)`;
		if (detik % 3600 === 0) return `${detik / 3600} hour(s)`;
		if (detik % 60 === 0) return `${detik / 60} minute(s)`;
		return `${detik} s`;
	}

	async function muatJob() {
		loading = true;
		try {
			const res = await api.get<Job[]>('/jobs');
			if (res.data) {
				jobs = res.data;
				error = '';
			} else {
				error = res.error?.message ?? 'Failed to load jobs';
			}
		} catch {
			error = 'Cannot reach daemon';
		} finally {
			loading = false;
		}
	}

	async function muatRiwayat(id: string) {
		riwayatMuat = { ...riwayatMuat, [id]: true };
		try {
			const res = await api.get<Run[]>(`/jobs/${id}/runs?limit=10`);
			if (res.data) {
				riwayat = { ...riwayat, [id]: res.data };
			} else {
				error = res.error?.message ?? 'Failed to load run history';
			}
		} finally {
			riwayatMuat = { ...riwayatMuat, [id]: false };
		}
	}

	async function toggleRiwayat(id: string) {
		const buka = !riwayatBuka[id];
		riwayatBuka = { ...riwayatBuka, [id]: buka };
		if (buka && !riwayat[id]) {
			await muatRiwayat(id);
		}
	}

	async function jalankanSekarang(job: Job) {
		busyId = job.id;
		error = '';
		success = '';
		try {
			const res = await api.post<Run>(`/jobs/${job.id}/run`);
			if (!res.data) {
				error = res.error?.message ?? 'Job could not run';
				return;
			}
			const run = res.data;
			if (run.status === 'success') {
				success = `${job.name}: ${run.output || 'done'}`;
			} else {
				error = `${job.name} failed: ${run.error || 'unknown error'}`;
			}
			await muatJob();
			if (riwayatBuka[job.id]) await muatRiwayat(job.id);
		} catch {
			error = 'Cannot reach daemon';
		} finally {
			busyId = '';
		}
	}

	async function ubahAktif(job: Job) {
		busyId = job.id;
		error = '';
		try {
			const res = await api.patch<Job>(`/jobs/${job.id}`, { enabled: !job.enabled });
			if (!res.data) {
				error = res.error?.message ?? 'Could not update the job';
				return;
			}
			jobs = jobs.map((j) => (j.id === job.id ? res.data! : j));
			success = `${job.name} ${res.data.enabled ? 'enabled' : 'paused'}.`;
		} finally {
			busyId = '';
		}
	}

	async function hapus(job: Job) {
		if (!confirm(`Delete "${job.name}"? Its run history is removed too.`)) return;
		busyId = job.id;
		try {
			const res = await api.delete(`/jobs/${job.id}`);
			if (res.error) {
				error = res.error.message;
				return;
			}
			jobs = jobs.filter((j) => j.id !== job.id);
			success = `${job.name} deleted.`;
		} finally {
			busyId = '';
		}
	}

	async function tambahJob() {
		menyimpan = true;
		error = '';
		success = '';
		try {
			const res = await api.post<Job>('/jobs', {
				name: namaBaru.trim() || KINDS[kindBaru].label,
				kind: kindBaru,
				interval_seconds: intervalBaru
			});
			if (!res.data) {
				error = res.error?.message ?? 'Could not create the job';
				return;
			}
			jobs = [...jobs, res.data].sort((a, b) => a.name.localeCompare(b.name));
			success = `${res.data.name} scheduled: ${formatInterval(res.data.interval_seconds)}.`;
		} catch {
			error = 'Cannot reach daemon';
		} finally {
			menyimpan = false;
		}
	}

	onMount(muatJob);
</script>

<svelte:head>
	<title>Background jobs · Razad</title>
</svelte:head>

<h1>Background jobs</h1>
<p class="text-muted lead">
	Recurring work the daemon runs on its own schedule. A job keeps its run history, so it is easy to
	tell whether it actually did anything.
</p>

{#if error}
	<div class="banner error">{error}</div>
{/if}
{#if success}
	<div class="banner success">{success}</div>
{/if}

<div class="grid">
	<Card title="Schedule">
		{#if loading}
			<p class="text-muted">Loading…</p>
		{:else if jobs.length === 0}
			<div class="empty-state">
				<div class="empty-icon">◷</div>
				<p class="empty-title">No jobs scheduled</p>
				<p class="text-muted meta">Add one below, or restart the daemon to get the defaults.</p>
			</div>
		{:else}
			<div class="jobs">
				{#each jobs as job (job.id)}
					<article class="job" class:nonaktif={!job.enabled}>
						<div class="job-head">
							<div>
								<h3>{job.name}</h3>
								<p class="text-muted meta">
									{labelKind(job.kind)} · {formatInterval(job.interval_seconds)}
								</p>
							</div>
							<span class="badge" class:aktif={job.enabled}>
								{job.enabled ? 'Active' : 'Paused'}
							</span>
						</div>

						<dl class="times">
							<div><dt>Last run</dt><dd>{formatWaktu(job.last_run_at)}</dd></div>
							<div><dt>Next run</dt><dd>{formatWaktu(job.next_run_at)}</dd></div>
						</dl>

						<div class="actions">
							<Button
								variant="primary"
								size="sm"
								disabled={busyId === job.id}
								onclick={() => jalankanSekarang(job)}
							>
								{busyId === job.id ? 'Running…' : 'Run now'}
							</Button>
							<Button
								variant="secondary"
								size="sm"
								disabled={busyId === job.id}
								onclick={() => ubahAktif(job)}
							>
								{job.enabled ? 'Pause' : 'Resume'}
							</Button>
							<Button variant="ghost" size="sm" onclick={() => toggleRiwayat(job.id)}>
								{riwayatBuka[job.id] ? 'Hide history' : 'History'}
							</Button>
							<Button variant="danger" size="sm" disabled={busyId === job.id} onclick={() => hapus(job)}>
								Delete
							</Button>
						</div>

						{#if riwayatBuka[job.id]}
							<div class="riwayat">
								{#if riwayatMuat[job.id]}
									<p class="text-muted meta">Loading history…</p>
								{:else if (riwayat[job.id] ?? []).length === 0}
									<p class="text-muted meta">This job has not run yet.</p>
								{:else}
									<ul>
										{#each riwayat[job.id] as run (run.id)}
											<li>
												<span class="run-status" class:gagal={run.status !== 'success'}>{run.status}</span>
												<span class="run-time">{formatWaktu(run.started_at)}</span>
												<span class="run-output">
													{run.status === 'success' ? run.output || 'done' : run.error || 'failed'}
												</span>
											</li>
										{/each}
									</ul>
								{/if}
							</div>
						{/if}
					</article>
				{/each}
			</div>
		{/if}
	</Card>

	<Card title="Add a job">
		{#if kindTersedia.length === 0}
			<p class="text-muted meta kosong">
				Every job kind already has a schedule. Delete one above if you want to recreate it.
			</p>
		{:else}
			<form
				class="form"
				onsubmit={(e) => {
					e.preventDefault();
					tambahJob();
				}}
			>
				<label>
					<span>Name</span>
					<input bind:value={namaBaru} placeholder={KINDS[kindBaru]?.label ?? ''} />
				</label>
				<label>
					<span>Kind</span>
					<select bind:value={kindBaru}>
						{#each kindTersedia as [kind, info]}
							<option value={kind}>{info.label}</option>
						{/each}
					</select>
				</label>
				<label>
					<span>Interval</span>
					<select bind:value={intervalBaru}>
						{#each INTERVALS as opt}
							<option value={opt.value}>{opt.label}</option>
						{/each}
					</select>
				</label>
				<div class="actions">
					<Button type="submit" variant="primary" disabled={menyimpan}>
						{menyimpan ? 'Scheduling…' : 'Schedule job'}
					</Button>
				</div>
			</form>
			<p class="text-muted meta hint">{KINDS[kindBaru]?.hint ?? ''}</p>
		{/if}
	</Card>
</div>

<style>
	h1 {
		margin-bottom: var(--space-4);
	}
	.lead {
		margin-bottom: var(--space-4);
		max-width: 70ch;
	}
	.grid {
		display: grid;
		gap: var(--space-4);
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
	.jobs {
		display: grid;
		gap: var(--space-3);
	}
	.job {
		padding: var(--space-4);
		border: 1px solid var(--border);
		border-radius: var(--radius-md);
		background: var(--surface);
	}
	.job.nonaktif {
		opacity: 0.75;
	}
	.job-head {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: var(--space-3);
	}
	h3 {
		margin: 0 0 0.25rem 0;
		font-size: var(--font-size-base);
	}
	.meta {
		font-size: var(--font-size-sm);
	}
	.badge {
		padding: 0.25rem 0.5rem;
		border-radius: var(--radius-sm);
		background: var(--surface-3);
		color: var(--text-secondary);
		font-size: var(--font-size-xs);
		white-space: nowrap;
	}
	.badge.aktif {
		color: var(--success, #2ea043);
	}
	.times {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: var(--space-3);
		margin: var(--space-3) 0 0 0;
	}
	.times div {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}
	dt {
		font-size: var(--font-size-xs);
		text-transform: uppercase;
		letter-spacing: 0.04em;
		color: var(--text-secondary);
	}
	dd {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--font-size-sm);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
		margin-top: var(--space-3);
	}
	.riwayat {
		margin-top: var(--space-3);
		border-top: 1px solid var(--border);
		padding-top: var(--space-3);
	}
	.riwayat ul {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: var(--space-2);
	}
	.riwayat li {
		display: grid;
		grid-template-columns: 5.5rem 9rem minmax(0, 1fr);
		gap: var(--space-2);
		font-size: var(--font-size-sm);
		align-items: baseline;
	}
	.run-status {
		font-family: var(--font-mono);
		font-size: var(--font-size-xs);
		color: var(--success, #2ea043);
	}
	.run-status.gagal {
		color: var(--danger);
	}
	.run-time {
		color: var(--text-secondary);
		font-family: var(--font-mono);
		font-size: var(--font-size-xs);
	}
	.run-output {
		word-break: break-word;
	}
	.empty-state {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-10) var(--space-4);
		text-align: center;
	}
	.empty-icon {
		font-size: 2rem;
		opacity: 0.3;
		margin-bottom: var(--space-2);
	}
	.empty-title {
		font-size: var(--font-size-base);
		font-weight: var(--font-weight-medium);
		color: var(--text);
	}
	.form {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: var(--space-3);
		align-items: end;
	}
	label {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}
	label span {
		font-size: var(--font-size-sm);
		color: var(--text-secondary);
	}
	input,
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
	.kosong {
		max-width: 60ch;
	}
	@media (max-width: 900px) {
		.form,
		.times {
			grid-template-columns: 1fr;
		}
		.riwayat li {
			grid-template-columns: 1fr;
		}
	}
</style>
