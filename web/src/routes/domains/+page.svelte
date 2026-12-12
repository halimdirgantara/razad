<script lang="ts">
		import Card from '$lib/components/Card.svelte';
		import Button from '$lib/components/Button.svelte';
		import { onMount } from 'svelte';

		type ProxyMode = 'render' | 'apply' | 'rollback';
		type SSLMode = 'issue' | 'renew';
		type AppSummary = {
			id: string;
			name: string;
			status?: string;
			runtime?: string;
			project_id?: string;
			start_cmd?: string;
		};
	type AppDetail = AppSummary & {
			git_url?: string;
		};

		let activeTab = $state<'proxy' | 'ssl'>('proxy');
		let loading = $state(false);
		let error = $state('');
		let success = $state('');
		let output = $state('');
		let outputLabel = $state('');
		let outputHint = $state('');

		let apps = $state<AppSummary[]>([]);
		let appsLoading = $state(true);
		let appsError = $state('');
		let appActionLoadingId = $state('');

		let proxyName = $state('web');
		let proxyDomain = $state('app.example.com');
		let proxyUpstreamHost = $state('127.0.0.1');
		let proxyUpstreamPort = $state(3000);
		let proxyTls = $state(true);
		let proxyBodyLimitMb = $state(20);

		type Cert = {
			id: string;
			domain_id: string;
			issuer: string;
			status: string;
			common_name: string;
			expires_at?: string | null;
			last_error?: string;
		};

		let certs = $state<Cert[]>([]);
		let certsLoading = $state(true);
		let certsError = $state('');
		let deletingCertId = $state('');

		let sslDomain = $state('app.example.com');
		let sslEmail = $state('ops@example.com');
		let sslWebroot = $state('/var/www/html');

		const quickPresets = [
			{
				label: 'Node app',
				name: 'node-web',
				domain: 'web.example.com',
				upstreamHost: '127.0.0.1',
				upstreamPort: 3000,
				tls: true,
				bodyLimitMb: 20,
			},
			{
				label: 'Service app',
				name: 'service-api',
				domain: 'api.example.com',
				upstreamHost: '10.0.0.12',
				upstreamPort: 8080,
				tls: false,
				bodyLimitMb: 50,
			},
		];

		function authHeaders(extra: Record<string, string> = {}) {
			return {
				'Content-Type': 'application/json',
				Authorization: `Bearer ${localStorage.getItem('razad_token')}`,
				...extra,
			};
		}

		function pretty(value: unknown): string {
			return JSON.stringify(value, null, 2);
		}

		function setPreview(label: string, hint: string, value: string) {
			outputLabel = label;
			outputHint = hint;
			output = value;
		}

		function proxyPayload() {
			return {
				name: proxyName,
				domain: proxyDomain,
				upstream_host: proxyUpstreamHost,
				upstream_port: proxyUpstreamPort,
				tls: proxyTls,
				body_limit_mb: proxyBodyLimitMb,
			};
		}

		function sslIssuePayload() {
			return {
				domain: sslDomain,
				email: sslEmail,
				webroot: sslWebroot,
			};
		}

		function suggestDomain(appName: string) {
			return `${appName.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '')}.example.com`;
		}

		function extractPort(startCmd?: string) {
			if (!startCmd) return null;
			const portMatch = startCmd.match(/--port\s+(\d{2,5})/i) ?? startCmd.match(/:(\d{2,5})/);
			if (!portMatch) return null;
			const port = Number(portMatch[1]);
			return Number.isInteger(port) && port > 0 && port <= 65535 ? port : null;
		}

		function seedProxyFromApp(app: AppDetail) {
			proxyName = app.name;
			proxyDomain = suggestDomain(app.name);
			sslDomain = proxyDomain;
			const port = extractPort(app.start_cmd);
			if (port) proxyUpstreamPort = port;
		}

		async function loadAppDetail(appId: string) {
			const res = await fetch(`/api/v1/apps/${appId}`, {
				headers: authHeaders({ Accept: 'application/json' }),
			});
			if (!res.ok) return null;
			return (await res.json()) as AppDetail;
		}

		async function prefillFromApp(app: AppSummary) {
			appActionLoadingId = app.id;
			try {
				const detail = await loadAppDetail(app.id);
				seedProxyFromApp(detail ?? app);
				success = `Loaded ${app.name} from /api/v1/apps/${app.id}.`;
				activeTab = 'proxy';
			} catch {
				error = 'Failed to load app details.';
			} finally {
				appActionLoadingId = '';
			}
		}

		async function deployApp(app: AppSummary) {
			appActionLoadingId = app.id;
			error = '';
			success = '';
			try {
				const res = await fetch(`/api/v1/apps/${app.id}/deploy`, {
					method: 'POST',
					headers: authHeaders({ Accept: 'application/json' }),
				});
				const data = await res.json().catch(() => null);
				if (!res.ok) {
					error = data?.error?.message ?? 'App deploy failed.';
					return;
				}
				const nextApp = (data ?? app) as AppDetail;
				apps = apps.map((current) => (current.id === nextApp.id ? { ...current, ...nextApp } : current));
				success = `Deployment started for ${nextApp.name}.`;
				seedProxyFromApp(nextApp);
				activeTab = 'proxy';
			} catch {
				error = 'Failed to connect to daemon.';
			} finally {
				appActionLoadingId = '';
			}
		}

async function loadApps() {
			appsLoading = true;
			appsError = '';
			try {
				const res = await fetch('/api/v1/apps', {
					headers: authHeaders({ Accept: 'application/json' }),
				});
				if (!res.ok) {
					if (res.status === 401) {
						appsError = 'Please log in first to load your apps.';
					} else {
						appsError = 'Could not load apps from the daemon.';
					}
					apps = [];
					return;
				}
				apps = await res.json();
			} catch {
				appsError = 'Failed to connect to daemon.';
				apps = [];
			} finally {
				appsLoading = false;
			}
		}

		async function submitProxy(mode: ProxyMode) {
			loading = true;
			error = '';
			success = '';
			output = '';
			outputLabel = '';
			outputHint = '';
			try {
				const endpoint = mode === 'render'
					? '/api/v1/proxy/render'
					: mode === 'apply'
						? '/api/v1/proxy/apply'
						: '/api/v1/proxy/rollback';
				const res = await fetch(endpoint, {
					method: 'POST',
					headers: authHeaders(),
					body: JSON.stringify(proxyPayload()),
				});
				const data = await res.json().catch(() => null);
				if (!res.ok) {
					error = data?.error?.message ?? 'Proxy action failed.';
					return;
				}
				if (mode === 'render') {
					setPreview('Rendered Nginx config', 'Copy this block into nginx sites-available or use Apply to write it to disk.', data?.config ?? pretty(data));
					success = 'Config rendered successfully.';
				} else if (mode === 'apply') {
					setPreview('Apply result', 'The daemon wrote candidate, enabled, and backup paths.', pretty(data));
					success = 'Proxy config applied.';
				} else {
					setPreview('Rollback result', 'The daemon restored the backup snapshot for this binding.', pretty(data));
					success = 'Proxy config rolled back.';
				}
			} catch {
				error = 'Failed to connect to daemon.';
			} finally {
				loading = false;
			}
		}

		async function submitSSL(mode: SSLMode) {
			loading = true;
			error = '';
			success = '';
			output = '';
			outputLabel = '';
			outputHint = '';
			try {
				const endpoint = mode === 'issue' ? '/api/v1/ssl/issue' : '/api/v1/ssl/renew';
				const body = mode === 'issue' ? sslIssuePayload() : { domain: sslDomain };
				const res = await fetch(endpoint, {
					method: 'POST',
					headers: authHeaders(),
					body: JSON.stringify(body),
				});
				const data = await res.json().catch(() => null);
				if (!res.ok) {
					error = data?.error?.message ?? 'SSL action failed.';
					return;
				}
				if (mode === 'issue') {
					setPreview('Certbot issuance command', 'Run this after DNS points at the server and the webroot is reachable.', pretty(data));
					success = 'Certificate issuance command ready.';
				} else {
					setPreview('Certbot renewal command', 'Use this to confirm the renewal path for the chosen domain.', pretty(data));
					success = 'Renewal command ready.';
				}
			} catch {
				error = 'Failed to connect to daemon.';
			} finally {
				loading = false;
			}
		}

		function tanggalCert(iso?: string | null) {
			if (!iso) return '—';
			const d = new Date(iso);
			if (Number.isNaN(d.getTime())) return '—';
			return d.toLocaleDateString('en-GB', { day: '2-digit', month: 'short', year: 'numeric' });
		}

		async function loadCerts() {
			certsLoading = true;
			certsError = '';
			try {
				const res = await fetch('/api/v1/ssl/certificates', { headers: authHeaders() });
				if (!res.ok) {
					certsError = `Could not load certificates (${res.status})`;
					return;
				}
				certs = await res.json();
			} catch {
				certsError = 'Cannot reach daemon';
			} finally {
				certsLoading = false;
			}
		}

		async function deleteCert(cert: Cert) {
			if (!confirm(
				`Delete the certificate record for ${cert.common_name}?\n\n` +
				'This removes the record and Razad\'s local copy of the files. ' +
				'The certificate is NOT revoked at the CA.'
			)) return;
			error = '';
			success = '';
			deletingCertId = cert.id;
			try {
				const res = await fetch(`/api/v1/ssl/certificates/${cert.id}`, {
					method: 'DELETE',
					headers: authHeaders()
				});
				if (res.status !== 204) {
					const body = await res.json().catch(() => null);
					error = body?.error?.message ?? `Delete failed (${res.status})`;
					return;
				}
				certs = certs.filter((c) => c.id !== cert.id);
				success = `Certificate record for ${cert.common_name} deleted.`;
			} catch {
				error = 'Failed to connect to daemon.';
			} finally {
				deletingCertId = '';
			}
		}

		function applyPreset(preset: typeof quickPresets[number]) {
			proxyName = preset.name;
			proxyDomain = preset.domain;
			proxyUpstreamHost = preset.upstreamHost;
			proxyUpstreamPort = preset.upstreamPort;
			proxyTls = preset.tls;
			proxyBodyLimitMb = preset.bodyLimitMb;
			sslDomain = preset.domain;
		}

		onMount(() => {
			if (!sslDomain) sslDomain = proxyDomain;
			loadApps();
			loadCerts();
		});
	</script>

<svelte:head><title>Domains — Razad</title></svelte:head>

<div class="page-header">
	<div>
		<h1>Domains & SSL</h1>
		<p class="text-muted">Render, apply, and rollback Nginx bindings, then prepare certbot commands for TLS.</p>
	</div>
	<div class="header-actions">
		<Button variant={activeTab === 'proxy' ? 'primary' : 'secondary'} size="sm" onclick={() => activeTab = 'proxy'}>Proxy</Button>
		<Button variant={activeTab === 'ssl' ? 'primary' : 'secondary'} size="sm" onclick={() => activeTab = 'ssl'}>SSL</Button>
	</div>
</div>

<div class="grid">
	<div class="main-col">
		<Card title="Quick presets" padding="tight">
			<div class="preset-list">
				{#each quickPresets as preset}
					<button class="preset" onclick={() => applyPreset(preset)}>
						<div>
							<strong>{preset.label}</strong>
							<p class="text-muted">{preset.domain} → {preset.upstreamHost}:{preset.upstreamPort}</p>
						</div>
						<span class="preset-pill">Use</span>
					</button>
				{/each}
			</div>
		</Card>

		<Card title="Linked apps from /api/v1/apps" padding="tight">
			{#if appsLoading}
				<p class="text-muted">Loading apps from the daemon...</p>
			{:else if appsError}
				<div class="empty-state">
					<p class="err">{appsError}</p>
					<p class="text-muted">The page still works manually, but the app selector could not be loaded.</p>
				</div>
			{:else if apps.length === 0}
				<div class="empty-state">
					<p class="text-muted">No apps returned by the API yet. Create one in Applications first.</p>
					<a href="/apps"><Button variant="secondary" size="sm">Open Applications</Button></a>
				</div>
			{:else}
				<div class="app-list">
					{#each apps as app}
					<div class="app-row">
						<div>
							<strong>{app.name}</strong>
							<p class="text-muted">{app.status ?? 'unknown'} · {app.runtime ?? 'auto'} · {app.id}</p>
						</div>
						<div class="app-actions">
							<a href={`/apps/${app.id}`}><Button variant="ghost" size="sm">Open app</Button></a>
							<Button variant="secondary" size="sm" disabled={appActionLoadingId === app.id} onclick={() => prefillFromApp(app)}>Use details</Button>
							<Button variant="primary" size="sm" disabled={appActionLoadingId === app.id} onclick={() => deployApp(app)}>Deploy app</Button>
						</div>
					</div>
				{/each}
				</div>
			{/if}
		</Card>

		{#if activeTab === 'proxy'}
			<Card title="Proxy binding" padding="loose">
				<div class="form-grid">
					<div class="field">
						<label for="proxy-name">Binding name</label>
						<input id="proxy-name" bind:value={proxyName} placeholder="web" />
					</div>
					<div class="field">
						<label for="proxy-domain">Domain</label>
						<input id="proxy-domain" bind:value={proxyDomain} placeholder="app.example.com" />
					</div>
					<div class="field-row">
						<div class="field">
							<label for="proxy-host">Upstream host</label>
							<input id="proxy-host" bind:value={proxyUpstreamHost} placeholder="127.0.0.1" />
						</div>
						<div class="field narrow">
							<label for="proxy-port">Port</label>
							<input id="proxy-port" type="number" bind:value={proxyUpstreamPort} min="1" max="65535" />
						</div>
					</div>
					<div class="field-row">
						<div class="field narrow">
							<label for="proxy-limit">Body limit (MB)</label>
							<input id="proxy-limit" type="number" bind:value={proxyBodyLimitMb} min="0" />
						</div>
						<div class="field checkbox-field">
							<label for="proxy-tls">TLS enabled</label>
							<div class="toggle-row">
								<input id="proxy-tls" type="checkbox" bind:checked={proxyTls} />
								<span class="hint">Generate HTTPS server block and redirect HTTP to HTTPS.</span>
							</div>
						</div>
					</div>
				</div>

				<div class="actions">
					<Button variant="secondary" size="md" disabled={loading} onclick={() => submitProxy('render')}>Render config</Button>
					<Button variant="primary" size="md" disabled={loading} onclick={() => submitProxy('apply')}>Apply</Button>
					<Button variant="ghost" size="md" disabled={loading} onclick={() => submitProxy('rollback')}>Rollback</Button>
				</div>
			</Card>
		{:else}
			<Card title="SSL issuance" padding="loose">
				<div class="form-grid">
					<div class="field">
						<label for="ssl-domain">Domain</label>
						<input id="ssl-domain" bind:value={sslDomain} placeholder="app.example.com" />
					</div>
					<div class="field-row">
						<div class="field">
							<label for="ssl-email">Email</label>
							<input id="ssl-email" bind:value={sslEmail} placeholder="ops@example.com" />
						</div>
						<div class="field narrow">
							<label for="ssl-webroot">Webroot</label>
							<input id="ssl-webroot" bind:value={sslWebroot} placeholder="/var/www/html" />
						</div>
					</div>
				</div>
				<div class="actions">
					<Button variant="primary" size="md" disabled={loading} onclick={() => submitSSL('issue')}>Issue certificate</Button>
					<Button variant="secondary" size="md" disabled={loading} onclick={() => submitSSL('renew')}>Renew command</Button>
				</div>
			</Card>

			<Card title="Certificates" padding="loose">
				{#if certsError}
					<p class="banner error">{certsError}</p>
				{/if}
				{#if certsLoading}
					<p class="text-muted">Loading certificates…</p>
				{:else if certs.length === 0}
					<p class="text-muted">No certificate records yet. Issued certificates appear here for renewal tracking.</p>
				{:else}
					<div class="cert-table-wrap">
						<table class="cert-table">
							<thead>
								<tr>
									<th>Domain</th>
									<th>Status</th>
									<th>Expires</th>
									<th class="right">Action</th>
								</tr>
							</thead>
							<tbody>
								{#each certs as cert (cert.id)}
									<tr>
										<td>
											<span class="cert-domain">{cert.common_name}</span>
											{#if cert.last_error}
												<span class="cert-error">{cert.last_error}</span>
											{/if}
										</td>
										<td><span class="cert-status {cert.status}">{cert.status}</span></td>
										<td class="text-muted">{tanggalCert(cert.expires_at)}</td>
										<td class="right">
											<Button
												variant="ghost"
												size="sm"
												disabled={deletingCertId === cert.id || cert.status === 'issuing' || cert.status === 'renewing'}
												onclick={() => deleteCert(cert)}
											>
												{deletingCertId === cert.id ? 'Deleting…' : 'Delete'}
											</Button>
										</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
					<p class="text-muted cert-note">
						Deleting removes the record and Razad's local copy of the certificate files. It does not
						revoke the certificate at the CA, and certbot's own store is untouched.
					</p>
				{/if}
			</Card>
		{/if}

		<Card title="Preview" padding="loose">
			{#if error}
				<p class="banner error">{error}</p>
			{/if}
			{#if success}
				<p class="banner success">{success}</p>
			{/if}
			{#if output}
				<div class="output-header">
					<span class="output-label">{outputLabel}</span>
					<span class="text-muted">{outputHint}</span>
				</div>
				<pre class="output">{output}</pre>
			{:else}
				<p class="text-muted">Generate a proxy config or certbot command to see a preview here.</p>
			{/if}
		</Card>
	</div>

	<div class="side-col">
		<Card title="What this page does" padding="tight">
			<ul class="notes">
				<li>Compose Nginx server blocks for HTTP or HTTPS.</li>
				<li>Keep a rollback snapshot before promoting new config.</li>
				<li>Prepare certbot webroot issuance and renewal commands.</li>
				<li>Log every sensitive action to the audit trail.</li>
			</ul>
		</Card>

		<Card title="Suggested flow" padding="tight">
			<ol class="notes ordered">
				<li>Pick a preset or fill the proxy form.</li>
				<li>Render first to inspect the generated Nginx config.</li>
				<li>Apply when ready; rollback is one click away.</li>
				<li>Switch to SSL and issue the certificate after the DNS points here.</li>
			</ol>
		</Card>
	</div>
</div>

<style>
	h1 { margin: 0 0 var(--space-2); }
	.cert-table-wrap { overflow-x: auto; }
	.cert-table { width: 100%; border-collapse: collapse; font-size: var(--font-size-sm); }
	.cert-table th {
		text-align: left;
		padding: var(--space-2);
		font-size: var(--font-size-xs);
		text-transform: uppercase;
		letter-spacing: 0.05em;
		color: var(--text-muted);
		border-bottom: 1px solid var(--border);
	}
	.cert-table td { padding: var(--space-3) var(--space-2); border-bottom: 1px solid var(--border); vertical-align: top; }
	.cert-table tbody tr:last-child td { border-bottom: 0; }
	.cert-domain { display: block; font-weight: var(--font-weight-medium); }
	.cert-error { display: block; font-size: var(--font-size-xs); color: var(--danger); margin-top: 0.25rem; }
	.cert-status {
		display: inline-block;
		padding: 0.15rem 0.5rem;
		border-radius: 999px;
		background: var(--surface-3);
		color: var(--text-secondary);
		font-size: var(--font-size-xs);
	}
	.cert-status.issued,
	.cert-status.renewed { background: color-mix(in srgb, var(--success, #2ea043) 15%, transparent); color: var(--success, #2ea043); }
	.cert-status.failed { background: color-mix(in srgb, var(--danger) 15%, transparent); color: var(--danger); }
	.cert-status.issuing,
	.cert-status.renewing { background: color-mix(in srgb, var(--warning, #d29922) 18%, transparent); color: var(--warning, #d29922); }
	.cert-note { font-size: var(--font-size-xs); margin-top: var(--space-3); }
	.right { text-align: right; }
	.page-header {
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: var(--space-4);
		margin-bottom: var(--space-5);
	}
	.page-header p { max-width: 56rem; margin: 0; }
	.header-actions { display: flex; gap: var(--space-2); flex-wrap: wrap; }
	.grid {
		display: grid;
		grid-template-columns: minmax(0, 1.8fr) minmax(280px, 0.9fr);
		gap: var(--space-4);
		align-items: start;
	}
	.main-col, .side-col {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.preset-list {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: var(--space-3);
	}
	.preset {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: var(--space-3);
		padding: var(--space-3);
		background: var(--surface-2);
		border: 1px solid var(--border);
		border-radius: var(--radius-md);
		color: inherit;
		text-align: left;
		cursor: pointer;
	}
	.preset:hover { background: var(--surface-3); }
	.preset strong { display: block; margin-bottom: 0.125rem; }
	.preset p { margin: 0; font-size: var(--font-size-xs); }
	.preset-pill {
		padding: 0.2rem 0.5rem;
		border-radius: 999px;
		font-size: var(--font-size-xs);
		border: 1px solid var(--border);
		color: var(--text-muted);
		flex-shrink: 0;
	}
	.app-row {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: var(--space-3);
		flex-wrap: wrap;
	}
	.app-actions {
		display: flex;
		gap: var(--space-2);
		flex-wrap: wrap;
	}
	.form-grid { display: grid; gap: var(--space-4); }
	.field { display: flex; flex-direction: column; gap: var(--space-1); }
	.field-row { display: grid; grid-template-columns: minmax(0, 1fr) 220px; gap: var(--space-3); }
	.field.narrow { min-width: 0; }
	.checkbox-field { justify-content: flex-start; }
	.toggle-row { display: flex; align-items: center; gap: var(--space-2); min-height: 42px; }
	label {
		font-size: var(--font-size-sm);
		font-weight: var(--font-weight-medium);
		color: var(--text-secondary);
	}
	input {
		width: 100%;
		padding: var(--space-2) var(--space-3);
		background: var(--bg-alt);
		border: 1px solid var(--border);
		border-radius: var(--radius-sm);
		color: var(--text);
		font-size: var(--font-size-base);
		outline: none;
	}
	input:focus { border-color: var(--primary); }
	input[type='checkbox'] {
		width: 18px;
		height: 18px;
		padding: 0;
	}
	.hint {
		font-size: var(--font-size-xs);
		color: var(--text-muted);
	}
	.actions {
		display: flex;
		gap: var(--space-2);
		flex-wrap: wrap;
		margin-top: var(--space-1);
	}
	.banner {
		padding: var(--space-3);
		border-radius: var(--radius-sm);
		font-size: var(--font-size-sm);
		margin-bottom: var(--space-3);
	}
	.banner.error {
		background: var(--danger-bg);
		color: var(--danger);
		border: 1px solid var(--danger);
	}
	.banner.success {
		background: var(--success-bg);
		color: var(--success);
		border: 1px solid var(--success);
	}
	.output-header {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: var(--space-3);
		margin-bottom: var(--space-2);
	}
	.output-label {
		font-size: var(--font-size-xs);
		font-weight: var(--font-weight-semibold);
		text-transform: uppercase;
		letter-spacing: 0.04em;
		color: var(--text-muted);
	}
	.output {
		margin: 0;
		padding: var(--space-4);
		background: var(--bg-alt);
		border: 1px solid var(--border);
		border-radius: var(--radius-sm);
		color: var(--text);
		font-size: var(--font-size-xs);
		line-height: 1.6;
		overflow-x: auto;
		white-space: pre-wrap;
		word-break: break-word;
	}
	.notes {
		margin: 0;
		padding-left: var(--space-4);
		color: var(--text-secondary);
		font-size: var(--font-size-sm);
		display: grid;
		gap: var(--space-2);
	}
	.notes.ordered {
		list-style: decimal;
	}
	@media (max-width: 1080px) {
		.grid { grid-template-columns: 1fr; }
		.preset-list { grid-template-columns: 1fr; }
		.field-row { grid-template-columns: 1fr; }
	}
	@media (max-width: 720px) {
		.page-header { flex-direction: column; }
		.header-actions { width: 100%; }
	}
</style>
