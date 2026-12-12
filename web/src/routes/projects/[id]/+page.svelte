<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
	import DataTable from '$lib/components/DataTable.svelte';
	import { api } from '$lib/api/client';
	import { goto } from '$app/navigation';
	import { page } from '$app/stores';
	import { onMount } from 'svelte';

	type Project = {
		id: string;
		organization_id: string;
		name: string;
		slug: string;
		app_count: number;
		created_at: string;
		updated_at: string;
	};

	let project = $state<Project | null>(null);
	let apps = $state<Array<Record<string, unknown>>>([]);
	let loading = $state(true);
	let error = $state('');
	let notice = $state('');

	let editOpen = $state(false);
	let name = $state('');
	let slug = $state('');
	let saving = $state(false);
	let formError = $state('');
	let deleting = $state(false);

	const id = $derived($page.params.id ?? '');

	async function muat() {
		loading = true;
		error = '';
		const [p, a] = await Promise.all([
			api.get<Project>(`/projects/${id}`),
			api.get<Array<Record<string, unknown>>>(`/projects/${id}/apps`)
		]);
		if (p.error) error = p.error.message;
		else project = p.data ?? null;
		apps = a.error ? [] : (a.data ?? []);
		loading = false;
	}

	onMount(muat);

	function mulaiEdit() {
		if (!project) return;
		name = project.name;
		slug = project.slug;
		formError = '';
		editOpen = true;
	}

	async function simpan() {
		formError = '';
		if (!name.trim()) {
			formError = 'Project name is required.';
			return;
		}
		saving = true;
		const res = await api.patch<Project>(`/projects/${id}`, {
			name: name.trim(),
			slug: slug.trim()
		});
		saving = false;
		if (res.error) {
			formError =
				res.error.code === 'already_exists'
					? 'That slug is already used by another project.'
					: res.error.message;
			return;
		}
		project = res.data ?? project;
		editOpen = false;
		notice = 'Project updated.';
	}

	async function hapus() {
		if (!project) return;
		if (!confirm(`Delete project “${project.name}”? This cannot be undone.`)) return;
		deleting = true;
		const res = await api.delete(`/projects/${id}`);
		deleting = false;
		if (res.error) {
			notice =
				res.error.code === 'project_not_empty'
					? 'This project still holds apps. Move or delete them first.'
					: res.error.message;
			return;
		}
		goto('/projects');
	}

	function tanggal(nilai: unknown) {
		const d = new Date(String(nilai));
		if (Number.isNaN(d.getTime())) return '—';
		return d.toLocaleDateString('en-GB', { day: '2-digit', month: 'short', year: 'numeric' });
	}

	const columns = [
		{ key: 'name', label: 'Name' },
		{ key: 'runtime', label: 'Runtime', render: (v: unknown) => (v ? String(v) : '—') },
		{ key: 'status', label: 'Status' },
		{ key: 'updated_at', label: 'Updated', render: tanggal }
	];
</script>

<svelte:head><title>{project ? project.name : 'Project'} — Razad</title></svelte:head>

<p class="back"><a href="/projects">← All projects</a></p>

{#if loading}
	<Card title="Project"><p class="text-muted">Loading…</p></Card>
{:else if error}
	<Card title="Project">
		<div class="empty">
			<p class="error-msg">{error}</p>
			<Button variant="secondary" size="md" onclick={muat}>Try again</Button>
		</div>
	</Card>
{:else if project}
	<div class="page-head">
		<div>
			<h1>{project.name}</h1>
			<p class="meta">
				<span class="chip mono">{project.slug}</span>
				<span class="dot">·</span>
				{project.app_count}
				{project.app_count === 1 ? 'app' : 'apps'}
			</p>
		</div>
		<div class="head-actions">
			<a href={`/apps/create?project=${project.id}`}>
				<Button variant="primary" size="md">New app</Button>
			</a>
			<Button variant="secondary" size="md" onclick={mulaiEdit}>Edit</Button>
			<Button variant="ghost" size="md" disabled={deleting} onclick={hapus}>
				{deleting ? 'Deleting…' : 'Delete'}
			</Button>
		</div>
	</div>

	{#if notice}
		<div class="notice" role="status">
			<span>{notice}</span>
			<button class="notice-close" type="button" aria-label="Dismiss" onclick={() => (notice = '')}>✕</button>
		</div>
	{/if}

	{#if editOpen}
		<div class="form-wrap">
			<Card title="Edit project">
				<form onsubmit={(e) => { e.preventDefault(); simpan(); }}>
					<div class="field-row">
						<div class="field">
							<label for="edit-name">Name</label>
							<input id="edit-name" type="text" bind:value={name} required />
						</div>
						<div class="field">
							<label for="edit-slug">Slug</label>
							<input id="edit-slug" type="text" bind:value={slug} required />
						</div>
					</div>
					{#if formError}
						<p class="error-msg">{formError}</p>
					{/if}
					<div class="actions">
						<Button type="submit" variant="primary" size="md" disabled={saving}>
							{saving ? 'Saving…' : 'Save changes'}
						</Button>
						<Button variant="ghost" size="md" onclick={() => (editOpen = false)}>Cancel</Button>
					</div>
				</form>
			</Card>
		</div>
	{/if}

	<Card title="Applications in this project">
		{#if apps.length === 0}
			<div class="empty">
				<p class="empty-title">No apps in this project yet</p>
				<p class="text-muted">Deploy an app here and it will be grouped under this project.</p>
				<a href={`/apps/create?project=${project.id}`}>
					<Button variant="primary" size="md">Create app</Button>
				</a>
			</div>
		{:else}
			<DataTable
				{columns}
				rows={apps}
				emptyMessage="No applications found."
				onselect={(row) => goto(`/apps/${row.id}`)}
			/>
		{/if}
	</Card>
{:else}
	<Card title="Project"><p class="text-muted">Project not found.</p></Card>
{/if}

<style>
	.back { margin-bottom: var(--space-3); font-size: var(--font-size-sm); }
	.back a { color: var(--text-muted); text-decoration: none; }
	.back a:hover { color: var(--primary); }
	h1 { margin: 0; }
	.page-head {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: var(--space-4);
		margin-bottom: var(--space-4);
	}
	.head-actions { display: flex; gap: var(--space-2); flex-wrap: wrap; }
	.meta { margin: var(--space-1) 0 0; color: var(--text-muted); font-size: var(--font-size-sm); }
	.chip {
		font-size: var(--font-size-xs);
		padding: 2px var(--space-2);
		border: 1px solid var(--border);
		border-radius: 999px;
	}
	.dot { margin: 0 var(--space-1); }
	.form-wrap { margin-bottom: var(--space-4); }
	.field-row { display: flex; gap: var(--space-4); }
	.field { flex: 1; margin-bottom: var(--space-4); }
	label {
		display: block;
		font-size: var(--font-size-sm);
		font-weight: var(--font-weight-medium);
		color: var(--text-secondary);
		margin-bottom: var(--space-1);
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
	.actions { display: flex; gap: var(--space-2); }
	.error-msg { color: var(--danger); font-size: var(--font-size-sm); margin-bottom: var(--space-3); }
	.notice {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-3);
		margin-bottom: var(--space-4);
		padding: var(--space-3) var(--space-4);
		background: var(--bg-alt);
		border: 1px solid var(--border);
		border-radius: var(--radius-md);
		font-size: var(--font-size-sm);
	}
	.notice-close { background: none; border: 0; color: var(--text-muted); cursor: pointer; font-size: 1rem; }
	.empty { display: flex; flex-direction: column; gap: var(--space-3); align-items: flex-start; padding: var(--space-4) 0; }
	.empty-title { margin: 0; font-weight: var(--font-weight-semibold); }

	@media (max-width: 720px) {
		.page-head { flex-direction: column; align-items: stretch; }
		.field-row { flex-direction: column; gap: 0; }
	}
</style>
