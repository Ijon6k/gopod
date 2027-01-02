<script lang="ts">
	import { onMount } from 'svelte';

	interface HexCell {
		x: number;
		y: number;
		phase: number;
		speed: number;
		energy: number;
		glowTarget: number;
		accent: boolean;
		nextPulse: number;
	}

	interface Props {
		class?: string;
	}

	let { class: className = '' }: Props = $props();
	let canvasEl: HTMLCanvasElement | undefined = $state();

	function detectLightMode(): boolean {
		const root = document.documentElement;
		return (
			root.classList.contains('light') ||
			root.getAttribute('data-mode') === 'light' ||
			root.getAttribute('data-theme') === 'light'
		);
	}

	onMount(() => {
		const canvas = canvasEl;
		if (!canvas) return;
		const ctx = canvas.getContext('2d');
		if (!ctx) return;

		const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
		const HEX_R = 26;
		const HEX_W = Math.sqrt(3) * HEX_R;
		const HEX_H = 2 * HEX_R;
		const ROW_STEP = HEX_H * 0.75;
		const HOVER_RADIUS = 150;

		let cells: HexCell[] = [];
		let width = 0;
		let height = 0;
		let isLight = detectLightMode();
		let pointer = { x: -9999, y: -9999 };
		let rafId: number | null = null;
		let disposed = false;

		const traceHex = (cx: number, cy: number, r: number) => {
			ctx.beginPath();
			for (let i = 0; i < 6; i++) {
				const angle = (Math.PI / 180) * (60 * i - 30);
				const px = cx + r * Math.cos(angle);
				const py = cy + r * Math.sin(angle);
				if (i === 0) ctx.moveTo(px, py);
				else ctx.lineTo(px, py);
			}
			ctx.closePath();
		};

		const draw = (now: number, staticFrame = false) => {
			if (width <= 0 || height <= 0) return;
			ctx.clearRect(0, 0, width, height);

			for (let i = 0; i < cells.length; i++) {
				const cell = cells[i];

				if (!staticFrame && now >= cell.nextPulse) {
					cell.glowTarget = Math.random() < 0.075 ? 0.14 + Math.random() * 0.2 : 0;
					cell.nextPulse = now + 2000 + Math.random() * 4200;
				}

				const dx = cell.x - pointer.x;
				const dy = cell.y - pointer.y;
				const dist = Math.hypot(dx, dy);
				const hoverBoost = dist < HOVER_RADIUS ? (1 - dist / HOVER_RADIUS) * 0.24 : 0;

				const target = Math.max(cell.glowTarget, hoverBoost);
				if (staticFrame) {
					cell.energy = cell.glowTarget;
				} else {
					cell.energy += (target - cell.energy) * 0.045;
				}

				const wave = 0.014 * Math.sin(now * 0.0005 * cell.speed + cell.phase);
				const baseStroke = isLight ? 0.09 + wave * 1.1 : 0.032 + Math.max(0, wave + 0.014);

				traceHex(cell.x, cell.y, HEX_R - 1.5);

				if (cell.energy > 0.01) {
					if (isLight) {
						if (cell.accent || hoverBoost > 0.14) {
							ctx.fillStyle = `rgba(139, 92, 246, ${(cell.energy * 0.24).toFixed(3)})`;
							ctx.fill();
							ctx.strokeStyle = `rgba(139, 92, 246, ${(baseStroke + cell.energy * 0.55).toFixed(3)})`;
						} else if (hoverBoost > 0.02) {
							ctx.fillStyle = `rgba(79, 70, 229, ${(cell.energy * 0.22).toFixed(3)})`;
							ctx.fill();
							ctx.strokeStyle = `rgba(79, 70, 229, ${(baseStroke + cell.energy * 0.58).toFixed(3)})`;
						} else {
							ctx.fillStyle = `rgba(99, 102, 241, ${(cell.energy * 0.2).toFixed(3)})`;
							ctx.fill();
							ctx.strokeStyle = `rgba(99, 102, 241, ${(baseStroke + cell.energy * 0.48).toFixed(3)})`;
						}
					} else if (cell.accent) {
						ctx.fillStyle = `rgba(155, 140, 240, ${(cell.energy * 0.46).toFixed(3)})`;
						ctx.fill();
						ctx.strokeStyle = `rgba(155, 140, 240, ${(baseStroke + cell.energy * 0.85).toFixed(3)})`;
					} else {
						ctx.fillStyle = `rgba(216, 199, 255, ${(cell.energy * 0.36).toFixed(3)})`;
						ctx.fill();
						ctx.strokeStyle = `rgba(216, 199, 255, ${(baseStroke + cell.energy * 0.72).toFixed(3)})`;
					}
				} else {
					ctx.strokeStyle = isLight
						? `rgba(79, 70, 229, ${baseStroke.toFixed(3)})`
						: `rgba(255, 255, 255, ${baseStroke.toFixed(3)})`;
				}

				ctx.lineWidth = 1;
				ctx.stroke();
			}
		};

		const buildGrid = () => {
			const rect = canvas.getBoundingClientRect();
			width = rect.width;
			height = rect.height;
			if (width <= 0 || height <= 0) return;

			const dpr = Math.min(window.devicePixelRatio || 1, 2);
			canvas.width = Math.round(width * dpr);
			canvas.height = Math.round(height * dpr);
			ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

			cells = [];
			const rows = Math.ceil(height / ROW_STEP) + 2;
			const cols = Math.ceil(width / HEX_W) + 2;
			const now = performance.now();

			for (let r = -1; r < rows; r++) {
				const offsetX = Math.abs(r) % 2 === 0 ? 0 : HEX_W / 2;
				for (let c = -1; c < cols; c++) {
					const seedGlow = Math.random() < 0.055 ? 0.14 + Math.random() * 0.18 : 0;
					cells.push({
						x: c * HEX_W + offsetX,
						y: r * ROW_STEP,
						phase: Math.random() * Math.PI * 2,
						speed: 0.35 + Math.random() * 0.45,
						energy: reducedMotion.matches ? seedGlow : 0,
						glowTarget: seedGlow,
						accent: Math.random() < 0.32,
						nextPulse: now + Math.random() * 3800
					});
				}
			}

			draw(now, reducedMotion.matches);
		};

		const stopLoop = () => {
			if (rafId !== null) {
				cancelAnimationFrame(rafId);
				rafId = null;
			}
		};

		const tick = (now: number) => {
			if (disposed || document.hidden || reducedMotion.matches) {
				rafId = null;
				return;
			}
			draw(now, false);
			rafId = requestAnimationFrame(tick);
		};

		const startLoop = () => {
			if (disposed || document.hidden || reducedMotion.matches || rafId !== null) return;
			rafId = requestAnimationFrame(tick);
		};

		const handleVisibilityChange = () => {
			if (document.hidden) {
				stopLoop();
			} else {
				startLoop();
			}
		};

		const handleMotionChange = () => {
			if (reducedMotion.matches) {
				stopLoop();
				draw(performance.now(), true);
			} else {
				startLoop();
			}
		};

		const pointerTarget: HTMLElement | Window = canvas.parentElement ?? window;

		const handlePointerMove = (e: Event) => {
			const pe = e as PointerEvent;
			const rect = canvas.getBoundingClientRect();
			pointer = {
				x: pe.clientX - rect.left,
				y: pe.clientY - rect.top
			};
		};

		const handlePointerLeave = () => {
			pointer = { x: -9999, y: -9999 };
		};

		pointerTarget.addEventListener('pointermove', handlePointerMove, { passive: true });
		pointerTarget.addEventListener('pointerleave', handlePointerLeave, { passive: true });
		document.addEventListener('visibilitychange', handleVisibilityChange);
		reducedMotion.addEventListener('change', handleMotionChange);

		const ro = new ResizeObserver(() => {
			buildGrid();
		});
		ro.observe(canvas);

		const mo = new MutationObserver(() => {
			const nextLight = detectLightMode();
			if (nextLight !== isLight) {
				isLight = nextLight;
				draw(performance.now(), reducedMotion.matches);
			}
		});
		mo.observe(document.documentElement, {
			attributes: true,
			attributeFilter: ['class', 'data-mode', 'data-theme']
		});

		buildGrid();
		startLoop();

		return () => {
			disposed = true;
			stopLoop();
			ro.disconnect();
			mo.disconnect();
			pointerTarget.removeEventListener('pointermove', handlePointerMove);
			pointerTarget.removeEventListener('pointerleave', handlePointerLeave);
			document.removeEventListener('visibilitychange', handleVisibilityChange);
			reducedMotion.removeEventListener('change', handleMotionChange);
		};
	});
</script>

<canvas
	bind:this={canvasEl}
	aria-hidden="true"
	class="hex-mask pointer-events-none absolute inset-0 h-full w-full {className}"
></canvas>

<style>
	.hex-mask {
		mask-image: radial-gradient(ellipse 80% 78% at 48% 48%, #000 35%, transparent 100%);
		-webkit-mask-image: radial-gradient(ellipse 80% 78% at 48% 48%, #000 35%, transparent 100%);
	}
</style>
