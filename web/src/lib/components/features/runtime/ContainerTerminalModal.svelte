<script lang="ts">
	import { Terminal } from 'phosphor-svelte';
	import { Button, Modal } from '$lib/components/ui';
	import TerminalView from '$lib/components/ui/TerminalView.svelte';
	import type { Container } from '$lib/types';

	interface Props {
		/** The container to attach an interactive terminal to; null keeps the dialog closed. */
		container: Container | null;
		onclose: () => void;
	}

	let { container, onclose }: Props = $props();
	let isFullscreen = $state(false);

	$effect(() => {
		if (!container) {
			isFullscreen = false;
		}
	});

	let workloads = $derived(
		container
			? [
					{
						name: container.name,
						image: container.image,
						status: container.status
					}
				]
			: []
	);
</script>

<Modal
	open={!!container}
	{onclose}
	fullscreen={isFullscreen}
	icon={Terminal}
	title={container?.name ? `Interactive terminal — ${container.name}` : 'Interactive terminal'}
	subtitle={container?.image || 'Exec into running container'}
	size="2xl"
>
	{#if container}
		<div class="flex min-h-0 flex-1 flex-col gap-3">
			<TerminalView
				title={container.name}
				{workloads}
				selectedWorkload={container.name}
				height="460px"
				fullscreenStrategy="container"
				bind:isFullscreen
			/>

			{#if !isFullscreen}
				<div class="flex items-center justify-end">
					<Button variant="secondary" onclick={onclose}>Close</Button>
				</div>
			{/if}
		</div>
	{/if}
</Modal>
