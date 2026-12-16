# Baut das Browser-Bündel so, wie es der Builder von Prusa braucht. Der
# Builder holt Prusa Connect selbst nach .core/, lokal geschieht das hier.
#
#   make core      Prusa Connect nach .core/ holen und die beiden Pakete bauen
#   make ui-build  das Bündel nach ui/dist bauen
#
# Solange die @prusa-Pakete nicht auf npm liegen, kommen sie aus .core/
# (siehe ui/pnpm-workspace.yaml). CORE_REF muss zu core-ref in den Workflows
# und zu require.core in module.yaml passen.

CORE := .core
CORE_REF ?= v0.1.0-beta.4
export CI ?= true

.PHONY: core ui-build

$(CORE)/.git:
	git -c advice.detachedHead=false clone --quiet --depth 1 --branch $(CORE_REF) https://github.com/prusa3d/prusa-connect.git $(CORE)

# Die Bibliothek bringt die Vite-Konfiguration für das Bündel mit.
$(CORE)/packages/svelte/dist/build/module.js: | $(CORE)/.git
	cd $(CORE)/packages/svelte && pnpm install --frozen-lockfile && pnpm run build

$(CORE)/packages/typescript/dist/index.js: | $(CORE)/.git
	cd $(CORE)/packages/typescript && pnpm install --frozen-lockfile && pnpm run build

core: $(CORE)/packages/svelte/dist/build/module.js $(CORE)/packages/typescript/dist/index.js

# Mit eingechecktem pnpm-lock.yaml streng, ohne ihn wird einer erzeugt.
ui/node_modules/.modules.yaml: ui/package.json ui/pnpm-workspace.yaml | core
	cd ui && pnpm install $$(test -f pnpm-lock.yaml && echo --frozen-lockfile || echo --no-frozen-lockfile)

ui-build: ui/node_modules/.modules.yaml
	cd ui && pnpm run build
