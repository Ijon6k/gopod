<script lang="ts">
	import { onMount, type Snippet } from 'svelte';
	import HexMatrixCanvas from './HexMatrixCanvas.svelte';

	interface Props {
		title: string;
		subtitle: string;
		children: Snippet;
		belowCard?: Snippet;
	}

	let { title, subtitle, children, belowCard }: Props = $props();

	interface HighlightSlide {
		tag: string;
		title: string;
		desc: string;
	}

	const SLIDES: HighlightSlide[] = [
		{
			tag: 'Podman-native',
			title: 'Rootless containers, zero daemon overhead.',
			desc: 'Isolated per-user namespaces with native cgroups v2 limits and socket-based runtime orchestration.'
		},
		{
			tag: 'systemd Quadlet',
			title: 'Declarative services managed by Linux.',
			desc: 'Auto-generated .container and .pod units with reliable crash recovery and boot persistence.'
		},
		{
			tag: 'Caddy Ingress',
			title: 'Automatic HTTPS and WebSocket routing.',
			desc: 'Zero-config TLS certificates, bridge networking, and live log streaming right out of the box.'
		},
		{
			tag: 'CLI & MCP',
			title: 'Built for terminals and AI agents.',
			desc: 'Scoped bearer tokens, 60+ structured MCP tools, and one-line CLI deploys across every project.'
		}
	];

	const SLIDE_INTERVAL_MS = 5000;
	const SLIDE_SWAP_MS = 220;

	let appVersion = $state('');
	let activeSlide = $state(0);
	let slidePhase = $state<'idle' | 'leaving' | 'entering'>('idle');

	let swapTimeout: ReturnType<typeof setTimeout> | null = null;
	let slideInterval: ReturnType<typeof setInterval> | null = null;
	let prefersReducedMotion = false;

	function formatVersion(raw: unknown): string {
		if (typeof raw !== 'string') return '';
		const trimmed = raw.trim();
		if (!trimmed) return '';
		if (trimmed === 'dev' || trimmed === 'edge' || trimmed.startsWith('v')) return trimmed;
		return `v${trimmed}`;
	}

	function goToSlide(nextIdx: number) {
		if (nextIdx === activeSlide) return;
		if (swapTimeout) {
			clearTimeout(swapTimeout);
			swapTimeout = null;
		}
		if (prefersReducedMotion) {
			activeSlide = nextIdx;
			slidePhase = 'idle';
			return;
		}
		slidePhase = 'leaving';
		swapTimeout = setTimeout(() => {
			activeSlide = nextIdx;
			slidePhase = 'entering';
			requestAnimationFrame(() => {
				requestAnimationFrame(() => {
					slidePhase = 'idle';
				});
			});
			swapTimeout = null;
		}, SLIDE_SWAP_MS);
	}

	function startCarousel() {
		if (slideInterval || prefersReducedMotion || document.hidden) return;
		slideInterval = setInterval(() => {
			goToSlide((activeSlide + 1) % SLIDES.length);
		}, SLIDE_INTERVAL_MS);
	}

	function stopCarousel() {
		if (slideInterval) {
			clearInterval(slideInterval);
			slideInterval = null;
		}
	}

	function selectSlide(idx: number) {
		if (idx === activeSlide) return;
		goToSlide(idx);
		stopCarousel();
		startCarousel();
	}

	onMount(() => {
		const controller = new AbortController();
		const motionQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
		prefersReducedMotion = motionQuery.matches;

		fetch('/api/about', { signal: controller.signal })
			.then((res) => (res.ok ? res.json() : null))
			.then((data: { version?: unknown } | null) => {
				appVersion = formatVersion(data?.version);
			})
			.catch(() => {
				// Leave version empty when offline or unavailable
			});

		const handleVisibilityChange = () => {
			if (document.hidden) {
				stopCarousel();
			} else {
				startCarousel();
			}
		};

		const handleMotionChange = () => {
			prefersReducedMotion = motionQuery.matches;
			if (prefersReducedMotion) {
				stopCarousel();
				slidePhase = 'idle';
			} else {
				startCarousel();
			}
		};

		document.addEventListener('visibilitychange', handleVisibilityChange);
		motionQuery.addEventListener('change', handleMotionChange);
		startCarousel();

		return () => {
			controller.abort();
			stopCarousel();
			if (swapTimeout) {
				clearTimeout(swapTimeout);
				swapTimeout = null;
			}
			document.removeEventListener('visibilitychange', handleVisibilityChange);
			motionQuery.removeEventListener('change', handleMotionChange);
		};
	});

	let currentSlide = $derived(SLIDES[activeSlide]);
</script>

<div
	class="grid min-h-dvh w-full bg-[var(--bg-canvas)] text-[var(--text-primary)] lg:grid-cols-[1.15fr_1fr]"
>
	<!-- Left panel: Hexagonal matrix canvas & rotating product highlights -->
	<aside
		class="relative hidden flex-col justify-between overflow-hidden border-r border-[var(--border-subtle)] bg-[var(--bg-panel)] p-12 lg:flex xl:p-16"
	>
		<HexMatrixCanvas />
		<div class="left-ambient pointer-events-none absolute inset-0" aria-hidden="true"></div>

		<!-- Top brand header -->
		<header class="relative z-10 flex items-center justify-between">
			<div class="flex items-center gap-3">
				<img
					src="/logo-96.webp"
					alt="GOPOD"
					width="32"
					height="32"
					draggable="false"
					class="h-8 w-8 rounded-lg object-contain select-none"
				/>
				<span class="text-[15px] font-semibold tracking-tight text-[var(--text-primary)]">
					GOPOD
				</span>
				<span class="text-[12px] font-medium text-[var(--accent-text)]">rootless</span>
			</div>

			{#if appVersion}
				<span class="text-[12px] font-medium text-[var(--text-muted)]">{appVersion}</span>
			{/if}
		</header>

		<!-- Center rotating highlight copy -->
		<section class="relative z-10 my-auto max-w-[440px] py-12" aria-label="Platform highlights">
			<div
				class="slide-copy min-h-[156px]"
				class:is-leaving={slidePhase === 'leaving'}
				class:is-entering={slidePhase === 'entering'}
			>
				<p class="m-0 mb-3 text-[13px] font-medium text-[var(--accent-text)]">
					{currentSlide.tag}
				</p>
				<h1
					class="m-0 text-[34px] leading-[1.15] font-semibold tracking-[-0.025em] text-[var(--text-primary)] xl:text-[38px]"
				>
					{currentSlide.title}
				</h1>
				<p class="m-0 mt-4 text-[14.5px] leading-[1.6] text-[var(--text-tertiary)]">
					{currentSlide.desc}
				</p>
			</div>

			<div class="mt-8 flex items-center gap-2" role="tablist" aria-label="Select highlight">
				{#each SLIDES as slide, idx (slide.tag)}
					<button
						type="button"
						role="tab"
						aria-selected={idx === activeSlide}
						aria-label={`Show highlight ${idx + 1}: ${slide.tag}`}
						onclick={() => selectSlide(idx)}
						class="dot-progress h-1 cursor-pointer rounded-full border-0 p-0 {idx === activeSlide
							? 'w-8 bg-[var(--accent-text)]'
							: 'w-4 bg-[var(--border)] hover:bg-[var(--text-muted)]'}"
					></button>
				{/each}
			</div>
		</section>

		<!-- Quiet footer -->
		<footer
			class="relative z-10 flex items-center justify-between border-t border-[var(--border-subtle)] pt-6 text-[12px] text-[var(--text-muted)]"
		>
			<span>Self-hosted PaaS for Linux</span>
			<span>{appVersion ? `${appVersion} · AGPL-3.0` : 'AGPL-3.0'}</span>
		</footer>
	</aside>

	<!-- Right panel: Calm surface & single flat auth card -->
	<main
		class="relative flex flex-col items-center justify-center bg-[var(--bg-canvas)] px-6 py-12 sm:px-10"
	>
		<div class="right-ambient pointer-events-none absolute inset-0" aria-hidden="true"></div>

		<!-- Mobile brand header -->
		<div class="relative z-10 mb-8 flex items-center gap-2.5 lg:hidden">
			<img
				src="/logo-96.webp"
				alt="GOPOD"
				width="32"
				height="32"
				draggable="false"
				class="h-8 w-8 rounded-lg object-contain select-none"
			/>
			<span class="text-base font-semibold tracking-tight text-[var(--text-primary)]">GOPOD</span>
			<span class="text-[12px] font-medium text-[var(--accent-text)]">rootless</span>
		</div>

		<!-- Single clean flat card -->
		<div
			class="relative z-10 w-full max-w-[392px] rounded-2xl border border-[var(--border)] bg-[var(--bg-panel)] p-7 sm:p-8"
		>
			<div class="mb-6">
				<h2
					class="m-0 text-[21px] leading-tight font-semibold tracking-[-0.02em] text-[var(--text-primary)]"
				>
					{title}
				</h2>
				<p class="m-0 mt-1.5 text-[13.5px] leading-snug text-[var(--text-tertiary)]">
					{subtitle}
				</p>
			</div>

			{@render children()}
		</div>

		{#if belowCard}
			<div class="relative z-10 mt-6 text-center text-[12.5px] text-[var(--text-tertiary)]">
				{@render belowCard()}
			</div>
		{/if}
	</main>
</div>

<style>
	.left-ambient {
		background: radial-gradient(600px circle at 22% 18%, var(--accent-subtle), transparent 65%);
	}

	.right-ambient {
		background: radial-gradient(520px circle at 50% 42%, var(--accent-subtle), transparent 65%);
	}

	.slide-copy {
		transition:
			opacity 360ms cubic-bezier(0.22, 1, 0.36, 1),
			transform 360ms cubic-bezier(0.22, 1, 0.36, 1);
	}

	.slide-copy.is-leaving {
		opacity: 0;
		transform: translateY(4px);
	}

	.slide-copy.is-entering {
		opacity: 0;
		transform: translateY(-4px);
	}

	.dot-progress {
		transition:
			width 280ms cubic-bezier(0.22, 1, 0.36, 1),
			background-color 240ms ease;
	}
</style>
