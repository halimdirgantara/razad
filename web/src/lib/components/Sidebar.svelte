<script lang="ts">
	import { page } from '$app/stores';
	import { onMount } from 'svelte';
	import { api } from '$lib/api/client';
	import { currentUser } from '$lib/stores/auth';

	interface Props {
		mobileOpen?: boolean;
		onNavigate?: () => void;
	}

	let { mobileOpen = false, onNavigate }: Props = $props();

	// Versi dibaca dari daemon supaya label di sidebar tidak tertinggal dari
	// build yang benar-benar berjalan.
	let versi = $state('');
	let isOperator = $state(false);

	onMount(() => {
		void api.get<{ version: string }>('/system/info').then((res) => {
			if (res.data?.version) versi = res.data.version;
		});
		const unsubscribe = currentUser.subscribe((u) => {
			isOperator = Boolean(u?.is_operator);
		});
		return unsubscribe;
	});

	const navItems = [
		{ href: '/', label: 'Dashboard', icon: '◉' },
		{ href: '/projects', label: 'Projects', icon: '▤' },
		{ href: '/apps', label: 'Applications', icon: '⊞' },
		{ href: '/app-center', label: 'App Center', icon: '⊛' },
		{ href: '/deployments', label: 'Deployments', icon: '↻' },
		{ href: '/domains', label: 'Domains', icon: '◈' },
		{ href: '/databases', label: 'Databases', icon: '⛁' },
		{ href: '/backups', label: 'Backups', icon: '⇩' },
		{ href: '/services', label: 'Services', icon: '⚙' },
		{ href: '/logs', label: 'Logs', icon: '☰' },
		{ href: '/events', label: 'Events', icon: '⚡' },
		{ href: '/audit', label: 'Audit', icon: '◷' },
		{ href: '/jobs', label: 'Jobs', icon: '⏱' },
		{ href: '/notifications', label: 'Notifications', icon: '✦' },
		{ href: '/ai', label: 'Assistant', icon: '◆' },
		{ href: '/policies', label: 'Policies', icon: '⊡' },
		{ href: '/organization', label: 'Organization', icon: '☰' },
		{ href: '/settings', label: 'Settings', icon: '⚙' },
	];

	// Kelompok ditulis dengan href, bukan indeks, supaya menyisipkan menu baru
	// tidak menggeser halaman ke kelompok yang salah.
	const kelompok = [
		{ name: 'Overview', hrefs: ['/'] },
		{
			name: 'Infrastructure',
			hrefs: ['/projects', '/apps', '/app-center', '/deployments', '/domains', '/databases', '/backups', '/services']
		},
		{ name: 'Observability', hrefs: ['/logs', '/events', '/audit'] },
		{ name: 'Automation', hrefs: ['/jobs', '/notifications', '/ai', '/policies'] },
		{ name: 'System', hrefs: ['/organization', '/settings'] }
	];

	// These surfaces are daemon-wide (all backups, every job, the all-app log
	// feed), so they are hidden from members instead of failing with 403.
	const operatorOnly = new Set(['/backups', '/jobs', '/logs']);
	const sections = kelompok.map((k) => ({
		name: k.name,
		items: k.hrefs
			.map((href) => navItems.find((i) => i.href === href))
			.filter((i): i is (typeof navItems)[number] => Boolean(i))
			.filter((i) => isOperator || !operatorOnly.has(i.href))
	}));
</script>

<aside class="sidebar" class:mobile-open={mobileOpen}>
	<div class="sidebar-brand">
		<img class="brand-logo" src="/razad-logo.png" alt="Razad" />
		<span class="brand-name">Razad</span>
		{#if versi}<span class="brand-version">{versi}</span>{/if}
		<button class="sidebar-close" type="button" aria-label="Close navigation" onclick={onNavigate}>✕</button>
	</div>
	<nav class="sidebar-nav">
		{#each sections as section}
			<div class="nav-section">
				<span class="nav-section-title">{section.name}</span>
				<ul>
					{#each section.items as item}
						<li>
							<a
								href={item.href}
								class="nav-link"
								class:active={$page.url.pathname === item.href ||
									(item.href !== '/' && $page.url.pathname.startsWith(item.href + '/'))}
								onclick={onNavigate}
							>
								<span class="nav-icon">{item.icon}</span>
								<span class="nav-label">{item.label}</span>
							</a>
						</li>
					{/each}
				</ul>
			</div>
		{/each}
	</nav>
</aside>

<style>
	.sidebar {
		width: var(--sidebar-width);
		background: var(--surface);
		border-right: 1px solid var(--border);
		display: flex;
		flex-direction: column;
		flex-shrink: 0;
		overflow-y: auto;
		transition: transform 0.18s ease, box-shadow 0.18s ease;
	}
	.sidebar-brand {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-3) var(--space-4);
		border-bottom: 1px solid var(--border);
	}
	.brand-logo {
		width: 28px;
		height: 28px;
		border-radius: var(--radius-sm);
		flex-shrink: 0;
	}
	.brand-name {
		font-weight: var(--font-weight-bold);
		font-size: var(--font-size-base);
		color: var(--text);
	}
	.brand-version {
		font-size: var(--font-size-xs);
		color: var(--text-muted);
		margin-left: auto;
	}
	.sidebar-close {
		display: none;
		align-items: center;
		justify-content: center;
		width: 2rem;
		height: 2rem;
		border: 1px solid var(--border);
		border-radius: var(--radius-sm);
		background: transparent;
		color: var(--text);
		cursor: pointer;
		flex-shrink: 0;
	}
	.sidebar-nav {
		flex: 1;
		padding: var(--space-3) var(--space-2);
		overflow-y: auto;
	}
	.nav-section {
		margin-bottom: var(--space-4);
	}
	.nav-section-title {
		display: block;
		font-size: var(--font-size-xs);
		font-weight: var(--font-weight-semibold);
		color: var(--text-muted);
		text-transform: uppercase;
		letter-spacing: 0.05em;
		padding: 0 var(--space-2);
		margin-bottom: var(--space-1);
	}
	.nav-link {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		padding: var(--space-1) var(--space-2);
		border-radius: var(--radius-sm);
		color: var(--text-secondary);
		text-decoration: none;
		font-size: var(--font-size-sm);
		transition: background 0.12s, color 0.12s;
	}
	.nav-link:hover {
		background: var(--surface-2);
		color: var(--text);
		text-decoration: none;
	}
	.nav-link.active {
		background: var(--primary-bg);
		color: var(--primary);
	}
	.nav-icon {
		font-size: 0.875rem;
		width: 1.25rem;
		text-align: center;
		flex-shrink: 0;
		opacity: 0.7;
	}
	.nav-label {
		white-space: nowrap;
	}

	@media (max-width: 900px) {
		.sidebar {
			position: fixed;
			top: 0;
			left: 0;
			height: 100dvh;
			z-index: 220;
			box-shadow: var(--shadow-lg);
			transform: translateX(-100%);
		}

		.sidebar.mobile-open {
			transform: translateX(0);
		}

		.sidebar-close {
			display: inline-flex;
		}
	}
</style>
