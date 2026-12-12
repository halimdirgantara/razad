<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
	import { api } from '$lib/api/client';
	import { goto } from '$app/navigation';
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

	let projects = $state<Project[]>([]);
	let loading = $state(true);
	let error = $state('');
	let notice = $state('');

	let formOpen = $state(false);
	let editId = $state('');
	let name = $state('');
	let slug = $state('');
	let slugEdited = $state(false);
	let saving = $state(false);
	let formError = $state('');
	let busyId = $state('');

	function slugify(value: string) {
		const out = value
			.toLowerCase()
			.trim()
			.replace(/[^a-z0-9]+/g, '-')
			.replace(/^-+|-+$/g, '')
			.slice(0, 50)
			.replace(/-+$/g, '');
		return out;
	}

	function onNameInput() {
		if (!slugEdited) slug = slugify(name);
	}

	async function muat() {
		loading = true;
		error = '';
		const res = await api.get<Project[]>('/projects');
		if (res.error) error = res.error.message;
		else projects = res.data ?? [];
		loading = false;
	}

	onMount(muat);

	function bukaBuat() {
		editId = '';
		name = '';
		slug = '';
		slugEdited = false;
		formError = '';
		formOpen = true;
	}

	function mulaiEdit(p: Project) {
		editId = p.id;
		name = p.name;
		slug = p.slug;
		slugEdited = true;
		formError = '';
		formOpen = true;
	}

	function tutupForm() {
		formOpen = false;
		editId = '';
		formError = '';
	}

	async function simpan() {
		formError = '';
		if (!name.trim()) {
			formError = 'Project name is required.';
			return;
		}
		if (!slugify(slug)) {
			formError = 'Slug must be at least 2 characters: lowercase letters, numbers, hyphens.';
			return;
		}
		saving = true;
		const payload = { name: name.trim(), slug: slugify(slug) };
		const res = editId
			? await api.patch<Project>(`/projects/${editId}`, payload)
			: await api.post<Project>('/projects', payload);
		saving = false;
		if (res.error) {
			formError =
				res.error.code === 'already_exists'
					? 'That slug is already used by another project in this organization.'
					: res.error.message;
			return;
		}
		notice = editId ? 'Project updated.' : 'Project created.';
		tutupForm();
		await muat();
	}

	async function hapus(p: Project) {
		if (p.app_count > 0) {
			notice = `“${p.name}” still has ${p.app_count} app${p.app_count === 1 ? '' : 's'}. Open the project and move or delete them first.`;
			return;
		}
		if (!confirm(`Delete project “${p.name}”? This cannot be undone.`)) return;
		busyId = p.id;
		const res = await api.delete(`/projects/${p.id}`);
		busyId = '';
		if (res.error) {
			notice = res.error.message;
			return;
		}
		notice = 'Project deleted.';
		await muat();
	}

	function buka(p: Project) {
		goto(`/projects/${p.id}`);
	}
</script>

<svelte:head><title>Projects — Razad</title></svelte:head>

<div class="page-head">
	<div>
		<h1>Projects</h1>
		<p class="text-muted subtitle">
			Group applications by product or environment. Every app belongs to exactly one project.
		</p>
	</div>
	<Button variant="primary" size="md" onclick={bukaBuat}>New project</Button>
</div>

{#if notice}
	<div class="notice" role="status">
		<span>{notice}</span>
		<button class="notice-close" type="button" aria-label="Dismiss" onclick={() => (notice = '')}>✕</button>
	</div>
{/if}

{#if formOpen}
	<div class="form-wrap">
		<Card title={editId ? 'Edit project' : 'New project'}>
			<form onsubmit={(e) => { e.preventDefault(); simpan(); }}>
				<div class="field-row">
					<div class="field">
						<label for="project-name">Name</label>
						<input
							id="project-name"
							type="text"
							bind:value={name}
							oninput={onNameInput}
							placeholder="Produksi"
							required
						/>
					</div>
					<div class="field">
						<label for="project-slug">Slug</label>
						<input
							id="project-slug"
							type="text"
							bind:value={slug}
							oninput={() => (slugEdited = true)}
							placeholder="produksi"
							required
						/>
						<span class="hint">Used in URLs and app slugs; lowercase letters, numbers, hyphens.</span>
					</div>
				</div>

				{#if formError}
					<p class="error-msg">{formError}</p>
				{/if}

				<div class="actions">
					<Button type="submit" variant="primary" size="md" disabled={saving}>
						{saving ? 'Saving…' : editId ? 'Save changes' : 'Create project'}
					</Button>
					<Button variant="ghost" size="md" onclick={tutupForm}>Cancel</Button>
				</div>
			</form>
		</Card>
	</div>
{/if}

{#if loading}
	<Card title="Projects"><p class="text-muted">Loading…</p></Card>
{:else if error}
	<Card title="Projects">
		<div class="empty">
			<p class="error-msg">{error}</p>
			<Button variant="secondary" size="md" onclick={muat}>Try again</Button>
		</div>
	</Card>
{:else if projects.length === 0}
	<Card title="Projects">
		<div class="empty">
			<p class="empty-title">No projects yet</p>
			<p class="text-muted">
				Create one to group your apps. The first app you deploy also gets a personal project
				automatically.
			</p>
			<Button variant="primary" size="md" onclick={bukaBuat}>Create the first project</Button>
		</div>
	</Card>
{:else}
	<div class="grid">
		{#each projects as p (p.id)}
			<article class="project-card">
				<div class="project-top">
					<button class="project-name" type="button" onclick={() => buka(p)}>{p.name}</button>
					<span class="chip mono">{p.slug}</span>
				</div>
				<p class="meta">
					{p.app_count}
					{p.app_count === 1 ? 'app' : 'apps'}
					<span class="dot">·</span>
					updated {new Date(p.updated_at).toLocaleDateString('en-GB', { day: '2-digit', month: 'short', year: 'numeric' })}
				</p>
				<div class="project-actions">
					<Button variant="secondary" size="sm" onclick={() => buka(p)}>Open</Button>
					<Button variant="ghost" size="sm" onclick={() => mulaiEdit(p)}>Edit</Button>
					<Button
						variant="ghost"
						size="sm"
						disabled={busyId === p.id}
						onclick={() => hapus(p)}
					>
						{busyId === p.id ? 'Deleting…' : 'Delete'}
					</Button>
				</div>
			</article>
		{/each}
	</div>
{/if}

<style>
	h1 { margin: 0; }
	.page-head {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: var(--space-4);
		margin-bottom: var(--space-4);
	}
	.subtitle { margin: var(--space-1) 0 0; max-width: 56ch; }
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
	.hint { display: block; margin-top: var(--space-1); font-size: var(--font-size-xs); color: var(--text-muted); }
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
	.grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
		gap: var(--space-4);
	}
	.project-card {
		background: var(--surface);
		border: 1px solid var(--border);
		border-radius: var(--radius-md);
		padding: var(--space-4);
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
	}
	.project-top { display: flex; align-items: center; justify-content: space-between; gap: var(--space-2); }
	.project-name {
		background: none;
		border: 0;
		padding: 0;
		color: var(--text);
		font-size: var(--font-size-lg);
		font-weight: var(--font-weight-semibold);
		text-align: left;
		cursor: pointer;
	}
	.project-name:hover { color: var(--primary); }
	.chip {
		font-size: var(--font-size-xs);
		padding: 2px var(--space-2);
		border: 1px solid var(--border);
		border-radius: 999px;
		color: var(--text-muted);
	}
	.meta { margin: 0; font-size: var(--font-size-sm); color: var(--text-muted); }
	.dot { margin: 0 var(--space-1); }
	.project-actions { display: flex; gap: var(--space-1); margin-top: auto; }
	.empty { display: flex; flex-direction: column; gap: var(--space-3); align-items: flex-start; padding: var(--space-4) 0; }
	.empty-title { margin: 0; font-weight: var(--font-weight-semibold); }

	@media (max-width: 720px) {
		.page-head { flex-direction: column; align-items: stretch; }
		.field-row { flex-direction: column; gap: 0; }
	}
</style>
