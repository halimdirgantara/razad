<script lang="ts">
	import Card from '$lib/components/Card.svelte';
	import Button from '$lib/components/Button.svelte';
	import { api } from '$lib/api/client';
	import { onMount } from 'svelte';
	import { page } from '$app/state';

	type Membership = { id: string; name: string; slug: string; role: string; owner_user_id: string };
	type Member = {
		id: string;
		organization_id: string;
		user_id: string;
		role: string;
		created_at: string;
		name: string;
		email: string;
	};
	type Me = { id: string; name: string; email: string };

	let organisasi = $state<Membership[]>([]);
	let orgId = $state('');
	let anggota = $state<Member[]>([]);
	let me = $state<Me | null>(null);
	let memuat = $state(true);
	let memuatAnggota = $state(false);
	let error = $state('');
	let sukses = $state('');

	let emailBaru = $state('');
	let roleBaru = $state('member');
	let menambah = $state(false);
	let sibukUser = $state('');

	function tanggal(iso: string) {
		const d = new Date(iso);
		if (Number.isNaN(d.getTime())) return '—';
		return d.toLocaleDateString('en-GB', { day: '2-digit', month: 'short', year: 'numeric' });
	}

	function orgAktif() {
		return organisasi.find((o) => o.id === orgId) ?? null;
	}

	function sayaAdmin() {
		if (!me) return false;
		return anggota.some((m) => m.user_id === me!.id && m.role === 'admin');
	}

	function pemilik(m: Member) {
		return orgAktif()?.owner_user_id === m.user_id;
	}

	async function muatOrganisasi() {
		const res = await api.get<Membership[]>('/orgs');
		if (!res.data) {
			error = res.error?.message ?? 'Could not load organizations';
			memuat = false;
			return;
		}
		organisasi = res.data;
		const dariQuery = page.url.searchParams.get('org');
		const dipilih = organisasi.find((o) => o.id === dariQuery) ?? organisasi[0];
		if (dipilih) {
			orgId = dipilih.id;
			await muatAnggota();
		}
		memuat = false;
	}

	async function muatAnggota() {
		if (!orgId) return;
		memuatAnggota = true;
		const res = await api.get<Member[]>(`/orgs/${orgId}/members`);
		memuatAnggota = false;
		if (!res.data) {
			error = res.error?.message ?? 'Could not load members';
			return;
		}
		anggota = res.data;
		error = '';
	}

	async function pilihOrganisasi() {
		error = '';
		sukses = '';
		await muatAnggota();
	}

	async function tambahAnggota() {
		error = '';
		sukses = '';
		const email = emailBaru.trim();
		if (!email) {
			error = 'Enter the email of an existing Razad account.';
			return;
		}
		menambah = true;
		const res = await api.post<Member>(`/orgs/${orgId}/members`, { email, role: roleBaru });
		menambah = false;
		if (!res.data) {
			error = res.error?.message ?? 'Could not add the member';
			return;
		}
		emailBaru = '';
		roleBaru = 'member';
		sukses = `${res.data.name} was added to the organization.`;
		await muatAnggota();
	}

	async function ubahRole(m: Member, role: string) {
		error = '';
		sukses = '';
		if (role === m.role) return;
		sibukUser = m.user_id;
		const res = await api.patch<{ ok: boolean }>(`/orgs/${orgId}/members/${m.user_id}`, { role });
		sibukUser = '';
		if (res.error) {
			error = res.error.message;
			await muatAnggota();
			return;
		}
		sukses = `${m.name} is now ${role === 'admin' ? 'an admin' : 'a member'}.`;
		await muatAnggota();
	}

	async function keluarkan(m: Member) {
		if (!confirm(`Remove ${m.name} (${m.email}) from this organization?`)) return;
		error = '';
		sukses = '';
		sibukUser = m.user_id;
		const res = await api.delete<{ ok: boolean }>(`/orgs/${orgId}/members/${m.user_id}`);
		if (res.error) {
			error = res.error.message;
		} else {
			sukses = `${m.name} was removed.`;
			await muatAnggota();
		}
		sibukUser = '';
	}

	onMount(async () => {
		const res = await api.get<Me>('/auth/me');
		if (res.data) me = res.data;
		await muatOrganisasi();
	});
</script>

<svelte:head><title>Organization — Razad</title></svelte:head>

<h1>Organization</h1>

{#if error}
	<div class="banner error">{error}</div>
{/if}
{#if sukses}
	<div class="banner success">{sukses}</div>
{/if}

{#if memuat}
	<p class="muted">Loading organization…</p>
{:else if organisasi.length === 0}
	<Card title="No organization yet" padding="loose">
		<p class="muted">Your organization is created the first time you open Projects.</p>
	</Card>
{:else}
	<Card title="Members" padding="loose">
		{#if organisasi.length > 1}
			<label class="org-picker">
				<span>Organization</span>
				<select bind:value={orgId} onchange={pilihOrganisasi}>
					{#each organisasi as o}
						<option value={o.id}>{o.name} ({o.role})</option>
					{/each}
				</select>
			</label>
		{:else}
			<p class="muted meta">
				{organisasi[0].name} · {organisasi[0].slug}
			</p>
		{/if}

		{#if memuatAnggota}
			<p class="muted">Loading members…</p>
		{:else}
			<div class="table-wrap">
				<table>
					<thead>
						<tr>
							<th>Member</th>
							<th>Role</th>
							<th>Joined</th>
							{#if sayaAdmin()}<th class="right">Actions</th>{/if}
						</tr>
					</thead>
					<tbody>
						{#each anggota as m (m.user_id)}
							<tr>
								<td>
									<div class="nama">
										{m.name}
										{#if me && m.user_id === me.id}<span class="anda">you</span>{/if}
									</div>
									<div class="email">{m.email}</div>
								</td>
								<td>
									{#if pemilik(m)}
										<span class="chip owner">owner</span>
									{:else if sayaAdmin()}
										<select
											value={m.role}
											disabled={sibukUser === m.user_id}
											onchange={(e) => ubahRole(m, e.currentTarget.value)}
										>
											<option value="member">member</option>
											<option value="admin">admin</option>
										</select>
									{:else}
										<span class="chip">{m.role}</span>
									{/if}
								</td>
								<td class="tanggal">{tanggal(m.created_at)}</td>
								{#if sayaAdmin()}
									<td class="right">
										{#if pemilik(m)}
											<span class="muted meta">Owner cannot be removed</span>
										{:else}
											<Button
												variant="ghost"
												size="sm"
												disabled={sibukUser === m.user_id}
												onclick={() => keluarkan(m)}
											>
												Remove
											</Button>
										{/if}
									</td>
								{/if}
							</tr>
						{/each}
					</tbody>
				</table>
			</div>

			{#if sayaAdmin()}
				<div class="divider"></div>
				<form
					class="add-form"
					onsubmit={(e) => {
						e.preventDefault();
						tambahAnggota();
					}}
				>
					<div class="field grow">
						<label for="member-email">Add an existing account</label>
						<input id="member-email" type="email" bind:value={emailBaru} placeholder="teammate@example.com" />
					</div>
					<div class="field">
						<label for="member-role">Role</label>
						<select id="member-role" bind:value={roleBaru}>
							<option value="member">member</option>
							<option value="admin">admin</option>
						</select>
					</div>
					<Button type="submit" variant="primary" disabled={menambah}>
						{menambah ? 'Adding…' : 'Add member'}
					</Button>
				</form>
				<p class="hint">
					The person needs a Razad account on this daemon first. There is no invitation email —
					create the account, then add it here. Admins can add, demote, and remove members.
				</p>
			{:else}
				<p class="hint">Only organization admins can change members.</p>
			{/if}
		{/if}
	</Card>
{/if}

<style>
	h1 {
		margin-bottom: var(--space-4);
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
	.muted {
		color: var(--text-muted);
	}
	.meta {
		font-size: var(--font-size-sm);
	}
	.org-picker {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
		max-width: 22rem;
		margin-bottom: var(--space-4);
	}
	.org-picker span {
		font-size: var(--font-size-sm);
		color: var(--text-secondary);
	}
	.table-wrap {
		overflow-x: auto;
	}
	table {
		width: 100%;
		border-collapse: collapse;
		font-size: var(--font-size-sm);
	}
	th {
		text-align: left;
		padding: var(--space-2);
		font-size: var(--font-size-xs);
		text-transform: uppercase;
		letter-spacing: 0.05em;
		color: var(--text-muted);
		border-bottom: 1px solid var(--border);
	}
	td {
		padding: var(--space-3) var(--space-2);
		border-bottom: 1px solid var(--border);
		vertical-align: middle;
	}
	tbody tr:last-child td {
		border-bottom: 0;
	}
	.nama {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		font-weight: var(--font-weight-medium);
	}
	.email,
	.tanggal {
		color: var(--text-muted);
		font-size: var(--font-size-xs);
	}
	.anda {
		font-size: var(--font-size-xs);
		padding: 0.1rem 0.4rem;
		border-radius: 999px;
		background: var(--surface-3);
		color: var(--text-secondary);
	}
	.chip {
		display: inline-block;
		padding: 0.2rem 0.55rem;
		border-radius: 999px;
		background: var(--surface-3);
		color: var(--text-secondary);
		font-size: var(--font-size-xs);
	}
	.chip.owner {
		background: color-mix(in srgb, var(--primary) 18%, transparent);
		color: var(--primary);
	}
	select,
	input {
		padding: var(--space-2) var(--space-3);
		background: var(--bg-alt);
		border: 1px solid var(--border);
		border-radius: var(--radius-sm);
		color: var(--text);
		font-size: var(--font-size-sm);
	}
	.right {
		text-align: right;
	}
	.divider {
		height: 1px;
		background: var(--border);
		margin: var(--space-4) 0;
	}
	.add-form {
		display: flex;
		align-items: flex-end;
		gap: var(--space-3);
		flex-wrap: wrap;
	}
	.field {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}
	.field.grow {
		flex: 1;
		min-width: 15rem;
	}
	.field label {
		font-size: var(--font-size-sm);
		color: var(--text-secondary);
	}
	.hint {
		font-size: var(--font-size-xs);
		color: var(--text-muted);
		margin-top: var(--space-2);
	}
	@media (max-width: 720px) {
		.add-form {
			flex-direction: column;
			align-items: stretch;
		}
		.field.grow {
			min-width: 0;
		}
	}
</style>
