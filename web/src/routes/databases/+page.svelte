<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
	import { api } from '$lib/api/client';
	import { onMount } from 'svelte';

	type Credentials = {
		instance_id: string;
		username: string;
		password: string;
		database: string;
		host: string;
		port: number;
		connection_string: string;
		engine: string;
	};

	type DatabaseInstance = {
		id: string;
		owner_user_id: string;
		name: string;
		engine: string;
		version: string;
		host: string;
		port: number;
		username: string;
		password: string;
		database_name: string;
		status: string;
		connection_string: string;
		created_at: string;
		updated_at: string;
	};

	let databases = $state<DatabaseInstance[]>([]);
	let loading = $state(true);
	let error = $state('');
	let success = $state('');
	let creating = $state(false);
	let actionBusyId = $state('');

	let name = $state('');
	let engine = $state('postgresql');
	let version = $state('');

	// Kredensial tidak ikut di daftar; hanya diambil saat diminta eksplisit.
	let revealed = $state<Record<string, Credentials>>({});
	let revealBusyId = $state('');
	let revealError = $state('');

	async function toggleCredentials(db: DatabaseInstance) {
		revealError = '';
		if (revealed[db.id]) {
			const next = { ...revealed };
			delete next[db.id];
			revealed = next;
			return;
		}
		revealBusyId = db.id;
		const res = await api.get<Credentials>(`/databases/${db.id}/credentials`);
		revealBusyId = '';
		if (res.error || !res.data) {
			revealError = res.error?.message ?? 'Could not load credentials';
			return;
		}
		revealed = { ...revealed, [db.id]: res.data };
	}

	async function salin(nilai: string, label: string) {
		// Fallback ke execCommand: Clipboard API butuh secure context + izin,
		// dan panel ini sering dibuka lewat http:// di LAN.
		try {
			if (navigator.clipboard?.writeText) {
				await navigator.clipboard.writeText(nilai);
			} else {
				throw new Error('clipboard api unavailable');
			}
			success = `${label} copied to clipboard.`;
			return;
		} catch {
			/* lanjut ke fallback */
		}
		const area = document.createElement('textarea');
		area.value = nilai;
		area.setAttribute('readonly', '');
		area.style.position = 'fixed';
		area.style.opacity = '0';
		document.body.appendChild(area);
		area.select();
		try {
			const ok = document.execCommand('copy');
			success = ok ? `${label} copied to clipboard.` : '';
			if (!ok) revealError = 'Could not copy automatically — select the value and copy it manually.';
		} catch {
			revealError = 'Could not copy automatically — select the value and copy it manually.';
		} finally {
			document.body.removeChild(area);
		}
	}

	async function loadDatabases() {
		loading = true;
		try {
			const res = await api.get<DatabaseInstance[]>('/databases');
			if (res.data) {
				databases = res.data;
				error = '';
			} else {
				error = res.error?.message ?? 'Failed to load databases';
			}
		} catch {
			error = 'Cannot reach daemon';
		} finally {
			loading = false;
		}
	}

	async function createDatabase() {
		creating = true;
		error = '';
		success = '';
		try {
			const res = await api.post<{ instance: DatabaseInstance; initial_credentials: Credentials | null }>('/databases', {
				name,
				engine,
				version: version || undefined
			});
			if (!res.data) {
				error = res.error?.message ?? 'Failed to create database';
				return;
			}
			const created = res.data.instance;
			databases = [created, ...databases];
			if (res.data.initial_credentials) {
				revealed = { ...revealed, [created.id]: res.data.initial_credentials };
			}
			name = '';
			version = '';
			success = `${created.name} provisioned successfully. Copy the credentials now; later reveals are audited.`;
		} catch {
			error = 'Cannot reach daemon';
		} finally {
			creating = false;
		}
	}

	async function mutateDatabase(id: string, action: 'deploy' | 'stop' | 'restart' | 'status') {
		actionBusyId = id;
		error = '';
		success = '';
		try {
			const path = `/databases/${id}/${action}`;
			const res = action === 'status'
				? await api.get<DatabaseInstance>(path)
				: await api.post<DatabaseInstance>(path, {});
			if (!res.data) {
				error = res.error?.message ?? `Failed to ${action} database`;
				return;
			}
			const updated = res.data;
			databases = databases.map((db) => (db.id === updated.id ? updated : db));
			success = `${updated.name} ${action} successful.`;
		} catch {
			error = 'Cannot reach daemon';
		} finally {
			actionBusyId = '';
		}
	}

	onMount(loadDatabases);
</script>

<svelte:head><title>Databases — Razad</title></svelte:head>

<h1>Databases</h1>

{#if error}
	<div class="banner error">{error}</div>
{/if}
{#if success}
	<div class="banner success">{success}</div>
{/if}

<div class="grid">
	<Card title="Provision Database">
		<div class="form">
			<label>
				<span>Name</span>
				<input bind:value={name} placeholder="Primary PostgreSQL" />
			</label>
			<label>
				<span>Engine</span>
				<select bind:value={engine}>
					<option value="postgresql">PostgreSQL</option>
					<option value="mysql">MySQL</option>
					<option value="redis">Redis</option>
				</select>
			</label>
			<label>
				<span>Version <small>(optional)</small></span>
				<input bind:value={version} placeholder="Auto-detect default" />
			</label>
			<div class="actions">
				<Button variant="primary" onclick={createDatabase} disabled={creating || !name.trim()}>
					{creating ? 'Provisioning…' : 'Provision database'}
				</Button>
			</div>
		</div>
		<p class="text-muted meta">Creates the database record, credentials, and connection details for the selected engine.</p>
	</Card>

	<Card title="Database Instances">
		{#if loading}
			<div class="empty-state">
				<p class="text-muted meta">Loading databases…</p>
			</div>
		{:else if databases.length === 0}
			<div class="empty-state">
				<div class="empty-icon">⛁</div>
				<p class="empty-title">No databases provisioned</p>
				<p class="text-muted meta">Provision PostgreSQL, MySQL, or Redis instances from this page.</p>
			</div>
		{:else}
			<div class="instances">
				{#each databases as db}
					<article class="instance">
						<div class="instance-head">
							<div>
								<h3>{db.name}</h3>
								<p class="text-muted meta">{db.engine} · v{db.version} · {db.status}</p>
							</div>
							<span class="badge">{db.database_name}</span>
						</div>
						<div class="info-grid">
							<div>
								<span class="label">Host</span>
								<div class="secret-row">
									<input class="secret" readonly value={`${db.host}:${db.port}`} onclick={(e) => e.currentTarget.select()} />
									<button class="copy" type="button" onclick={() => salin(`${db.host}:${db.port}`, 'Host')}>Copy</button>
								</div>
							</div>
							<div>
								<span class="label">Username</span>
								<div class="secret-row">
									<input class="secret" readonly value={db.username} onclick={(e) => e.currentTarget.select()} />
									<button class="copy" type="button" onclick={() => salin(db.username, 'Username')}>Copy</button>
								</div>
							</div>
							{#if revealed[db.id]}
								<div>
									<span class="label">Password</span>
									<div class="secret-row">
										<input class="secret" readonly value={revealed[db.id].password} onclick={(e) => e.currentTarget.select()} />
										<button class="copy" type="button" onclick={() => salin(revealed[db.id].password, 'Password')}>Copy</button>
									</div>
								</div>
								<div>
									<span class="label">Connection</span>
									<div class="secret-row">
										<input class="secret" readonly value={revealed[db.id].connection_string} onclick={(e) => e.currentTarget.select()} />
										<button class="copy" type="button" onclick={() => salin(revealed[db.id].connection_string, 'Connection string')}>Copy</button>
									</div>
								</div>
							{:else}
								<div class="span-2">
									<span class="label">Credentials</span>
									<div class="secret-row">
										<code class="secret">••••••••</code>
										<Button variant="secondary" size="sm" disabled={revealBusyId === db.id} onclick={() => toggleCredentials(db)}>
											{revealBusyId === db.id ? 'Loading…' : 'Show password'}
										</Button>
									</div>
									<span class="hint">Each reveal is written to the audit log.</span>
								</div>
							{/if}
						</div>
						{#if revealed[db.id]}
							<div class="db-actions">
								<Button variant="ghost" size="sm" onclick={() => toggleCredentials(db)}>Hide credentials</Button>
							</div>
						{/if}
						{#if revealError}
							<p class="reveal-error">{revealError}</p>
						{/if}
						<div class="db-actions">
							<Button variant="secondary" onclick={() => mutateDatabase(db.id, 'status')} disabled={actionBusyId === db.id}>
								Refresh status
							</Button>
							{#if db.engine !== 'sqlite'}
								<Button variant="secondary" onclick={() => mutateDatabase(db.id, 'restart')} disabled={actionBusyId === db.id}>
									Restart
								</Button>
								<Button variant="secondary" onclick={() => mutateDatabase(db.id, 'stop')} disabled={actionBusyId === db.id}>
									Stop
								</Button>
								<Button variant="primary" onclick={() => mutateDatabase(db.id, 'deploy')} disabled={actionBusyId === db.id}>
									Deploy
								</Button>
							{/if}
						</div>
					</article>
				{/each}
			</div>
		{/if}
	</Card>
</div>

<style>
	h1 { margin-bottom: var(--space-4); }
	.grid { display: grid; gap: var(--space-4); }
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
	span { font-size: var(--font-size-sm); color: var(--text-secondary); }
	input, select {
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text);
	}
	.actions { display: flex; justify-content: flex-start; }
	.banner {
		padding: var(--space-2) var(--space-3);
		border-radius: var(--radius-sm);
		margin-bottom: var(--space-3);
		font-size: var(--font-size-sm);
	}
	.banner.error { border: 1px solid var(--danger); color: var(--danger); background: color-mix(in srgb, var(--danger) 14%, transparent); }
	.banner.success { border: 1px solid var(--success, #2ea043); color: var(--success, #2ea043); background: color-mix(in srgb, var(--success, #2ea043) 12%, transparent); }
	.empty-state {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-10) var(--space-4);
		text-align: center;
	}
	.empty-icon { font-size: 2rem; opacity: 0.3; margin-bottom: var(--space-2); }
	.empty-title { font-size: var(--font-size-base); font-weight: var(--font-weight-medium); color: var(--text); }
	.instances { display: grid; gap: var(--space-3); }
	.instance { padding: var(--space-4); border: 1px solid var(--border); border-radius: var(--radius-md); background: var(--surface); }
	.instance-head { display: flex; align-items: flex-start; justify-content: space-between; gap: var(--space-3); margin-bottom: var(--space-3); }
	h3 { margin: 0 0 0.25rem 0; font-size: var(--font-size-base); }
	.badge {
		padding: 0.25rem 0.5rem;
		border-radius: var(--radius-sm);
		background: var(--surface-3);
		color: var(--text-secondary);
		font-size: var(--font-size-xs);
		font-family: var(--font-mono);
	}
	.db-actions { display: flex; flex-wrap: wrap; gap: var(--space-2); margin-top: var(--space-3); }
	.info-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--space-3); }
	.info-grid > div { display: flex; flex-direction: column; gap: 0.25rem; }
	.label { font-size: var(--font-size-xs); text-transform: uppercase; letter-spacing: 0.04em; }
	code {
		padding: 0.5rem 0.625rem;
		border-radius: var(--radius-sm);
		background: var(--bg-alt);
		border: 1px solid var(--border);
		white-space: break-spaces;
		word-break: break-word;
	}
	.secret-row { display: flex; align-items: center; gap: var(--space-2); flex-wrap: wrap; }
	.secret {
		flex: 1;
		min-width: 12ch;
		padding: 0.5rem 0.625rem;
		border-radius: var(--radius-sm);
		background: var(--bg-alt);
		border: 1px solid var(--border);
		color: var(--text);
		font-family: var(--font-mono);
		font-size: var(--font-size-sm);
	}
	input.secret { cursor: text; }
	.copy {
		padding: 0.35rem 0.6rem;
		border-radius: var(--radius-sm);
		border: 1px solid var(--border);
		background: var(--surface);
		color: var(--text-secondary);
		font-size: var(--font-size-xs);
		cursor: pointer;
	}
	.copy:hover { color: var(--text); border-color: var(--text-muted); }
	.span-2 { grid-column: span 2; }
	.hint { font-size: var(--font-size-xs); color: var(--text-muted); }
	.reveal-error { color: var(--danger); font-size: var(--font-size-sm); margin-top: var(--space-2); }

	@media (max-width: 900px) {
		.form, .info-grid { grid-template-columns: 1fr; }
		.span-2 { grid-column: auto; }
	}
</style>
