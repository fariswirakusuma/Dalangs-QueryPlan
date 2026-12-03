<script lang="ts">
	// Icon only, no text. Sized by the caller (default 32x32).
	let { size = 32 }: { size?: number } = $props();
</script>

<svg
	viewBox="0 0 40 40"
	width={size}
	height={size}
	aria-hidden="true"
	xmlns="http://www.w3.org/2000/svg"
>
	<!-- Gunungan silhouette: a thin wayang-kulit leaf, the brand's mark. -->
	<path
		d="M20 3 C24 9 30 15 28 23 C26 29 22 33 20 37 C18 33 14 29 12 23 C10 15 16 9 20 3 Z"
		fill="#D97706"
		opacity="0.25"
	/>

	<!-- Database cylinders / coins: top and bottom gold, middle teal. -->
	<ellipse cx="20" cy="33" rx="14" ry="3.5" fill="#CA8A04" stroke="#0F172A" stroke-width="1.5" />
	<ellipse cx="20" cy="28" rx="11" ry="3" fill="#0D9488" stroke="#0F172A" stroke-width="1.5" />
	<ellipse cx="20" cy="23" rx="8" ry="2.5" fill="#EAB308" stroke="#0F172A" stroke-width="1.5" />

	<!-- Black peci, tilted slightly, with a gold border line at its base. -->
	<g transform="rotate(-8 20 17)">
		<path d="M12 18 L28 18 L24 10 L16 10 Z" fill="#0F172A" />
		<line x1="12" y1="18" x2="28" y2="18" stroke="#F59E0B" stroke-width="1.5" />
	</g>
</svg>
