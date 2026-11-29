<script lang="ts">
	import type { ComponentProps } from 'svelte';
	import { Select as KumoSelect } from 'kumo-svelte';

	type Props = ComponentProps<typeof KumoSelect>;

	let { value = $bindable(), required = true, ...rest }: Props = $props();
</script>

<KumoSelect bind:value {required} {...rest} />

