import type { AmberRenderer } from "@ambar/ui/lib/amber-renderer";

type Connection = EventTarget & { saveData?: boolean };

const COLOR_FILLS = { leaf: "bg-leaf", resin: "bg-resin", cloud: "bg-cloud", ink: "bg-ink", card: "bg-card" } as const;

let colorContext: CanvasRenderingContext2D | null = null;

function getColorContext() {
  if (colorContext !== null) return colorContext;

  const sample = document.createElement("canvas");

  sample.width = 1;
  sample.height = 1;
  colorContext = sample.getContext("2d", { willReadFrequently: true });

  return colorContext;
}

/** Enhances the server-rendered poster only when motion and GPU access are available. */
export function attachAmberInteraction(root: HTMLElement) {
  const preference = window.matchMedia?.("(prefers-reduced-motion: reduce)") ?? null;
  // SAFETY: connection is an optional browser extension; only saveData and EventTarget methods are read.
  const connection = (navigator as Navigator & { connection?: Connection }).connection;

  const cleanups = Array.from(root.querySelectorAll<HTMLElement>("[data-amber-specimen]"), (specimen) => {
    const control = specimen.querySelector<HTMLButtonElement>("[data-amber-control]");
    const drop = specimen.querySelector<HTMLElement>("[data-amber-drop]");
    const posters = Array.from(specimen.querySelectorAll<HTMLElement>("[data-amber-poster]"));

    if (!control || !drop) return () => {};

    const events = new AbortController();
    const options = { signal: events.signal };
    let renderer: AmberRenderer | null = null;
    let canvas: HTMLCanvasElement | null = null;
    let loading: AbortController | null = null;
    let disposed = false;
    let generation = 0;
    let visible = true;
    let pointerId: number | undefined;
    let activeKey: string | undefined;
    let ready = false;

    const allowed = () => !preference?.matches && !connection?.saveData;

    const setPostersHidden = (hidden: boolean) => {
      for (const poster of posters) {
        if (hidden) poster.style.visibility = "hidden";
        else poster.style.removeProperty("visibility");
      }
    };

    const showPoster = () => {
      ready = false;
      control.hidden = true;
      setPostersHidden(false);

      if (canvas) canvas.hidden = true;
    };

    const release = () => {
      const captured = pointerId;
      pointerId = undefined;
      activeKey = undefined;
      renderer?.release();

      if (captured !== undefined && control.hasPointerCapture?.(captured)) control.releasePointerCapture(captured);
    };

    const syncVisibility = () => {
      release();
      renderer?.suspend(!visible || document.hidden);
    };

    const color = (name: keyof typeof COLOR_FILLS): [number, number, number] => {
      // Resolve CSS colors through a shared 1x1 Canvas 2D, including color-mix/oklch tokens.
      const probe = document.createElement("span");

      probe.className = COLOR_FILLS[name];
      specimen.append(probe);
      const resolved = getComputedStyle(probe).backgroundColor;

      probe.remove();
      const context = getColorContext();

      if (!context) throw new Error("Color conversion unavailable");

      context.clearRect(0, 0, 1, 1);
      context.fillStyle = resolved;
      context.fillRect(0, 0, 1, 1);
      const { data } = context.getImageData(0, 0, 1, 1);

      return [(data[0] ?? 0) / 255, (data[1] ?? 0) / 255, (data[2] ?? 0) / 255];
    };

    const resolveBackground = () => {
      const surface = specimen.dataset.amberSurface;

      if (surface === "ink") return color("ink");

      if (surface === "cloud") return color("cloud");

      return color(document.documentElement.classList.contains("dark") ? "card" : "cloud");
    };

    const updatePreference = async () => {
      const attempt = ++generation;

      release();
      loading?.abort();
      loading = null;
      renderer?.dispose();
      renderer = null;
      canvas?.remove();
      canvas = null;
      showPoster();

      if (!allowed() || disposed) return;

      try {
        const { createAmberRenderer } = await import("@ambar/ui/lib/amber-renderer");

        if (disposed || attempt !== generation || !allowed()) return;

        const pendingCanvas = document.createElement("canvas");
        const request = new AbortController();

        canvas = pendingCanvas;
        loading = request;
        pendingCanvas.className = "absolute inset-0 size-full [&[hidden]]:hidden";
        pendingCanvas.setAttribute("aria-hidden", "true");
        pendingCanvas.hidden = true;
        drop.append(pendingCanvas);

        const candidate = await createAmberRenderer(pendingCanvas, {
          leaf: color("leaf"), resin: color("resin"),
          background: resolveBackground(),
          small: specimen.dataset.amberSize === "sprout",
          surfaceMapUrl: specimen.dataset.amberMap ?? "",
          signal: request.signal,
          onReady: () => {
            if (disposed || attempt !== generation || canvas !== pendingCanvas || !allowed()) return;

            ready = true;
            pendingCanvas.hidden = false;
            setPostersHidden(true);
            control.hidden = false;
          },
          onLost: () => {
            if (disposed || attempt !== generation) return;

            release();
            showPoster();
          },
        });

        if (disposed || attempt !== generation || request.signal.aborted) {
          candidate?.dispose();
          pendingCanvas.remove();

          return;
        }

        loading = null;
        renderer = candidate;

        if (!renderer) {
          pendingCanvas.remove();
          canvas = null;

          return;
        }

        syncVisibility();
      } catch {
        if (disposed || attempt !== generation) return;

        loading?.abort();
        loading = null;
        renderer?.dispose();
        renderer = null;
        canvas?.remove();
        canvas = null;
        showPoster();
      }
    };

    const pointerPosition = (event: PointerEvent) => {
      const rect = specimen.getBoundingClientRect();

      return { x: (event.clientX - rect.left) / rect.width, y: (event.clientY - rect.top) / rect.height };
    };

    const movePointer = (event: PointerEvent) => {
      if (!ready || !allowed() || event.pointerId !== pointerId) return;

      const { x, y } = pointerPosition(event);

      renderer?.move(x, y);
    };

    control.addEventListener("pointerdown", (event) => {
      if (!ready || !allowed() || !event.isPrimary || event.button !== 0 || pointerId !== undefined || activeKey !== undefined) return;

      pointerId = event.pointerId;
      control.setPointerCapture?.(pointerId);
      const { x, y } = pointerPosition(event);

      renderer?.press(x, y);
    }, options);
    control.addEventListener("pointermove", movePointer, { ...options, passive: true });

    const endPointer = (event: PointerEvent) => {
      if (event.pointerId !== pointerId) return;

      if (event.type === "pointerup") movePointer(event);

      release();
    };

    control.addEventListener("pointerup", endPointer, options);
    control.addEventListener("pointercancel", endPointer, options);
    control.addEventListener("lostpointercapture", endPointer, options);
    control.addEventListener("keydown", (event) => {
      if (!ready || !allowed() || (event.key !== " " && event.key !== "Enter")) return;

      event.preventDefault();

      if (event.repeat || pointerId !== undefined || activeKey !== undefined) return;

      activeKey = event.key;
      renderer?.press(.5, .5);
    }, options);
    control.addEventListener("keyup", (event) => {
      if (event.key !== activeKey) return;

      event.preventDefault();
      release();
    }, options);
    control.addEventListener("click", (event) => {
      if (!ready || !allowed() || event.detail !== 0 || pointerId !== undefined || activeKey !== undefined) return;

      renderer?.press(.5, .5);
      renderer?.release();
    }, options);
    control.addEventListener("blur", release, options);
    window.addEventListener("blur", release, options);
    window.addEventListener("resize", () => renderer?.resize(), options);
    document.addEventListener("visibilitychange", syncVisibility, options);
    preference?.addEventListener?.("change", updatePreference, options);
    connection?.addEventListener?.("change", updatePreference, options);

    const observer = "IntersectionObserver" in window ? new IntersectionObserver(([entry]) => {
      visible = entry?.isIntersecting ?? false;
      syncVisibility();
    }) : null;

    const resizeObserver = "ResizeObserver" in window ? new ResizeObserver(() => renderer?.resize()) : null;

    const themeObserver =
      specimen.dataset.amberSurface !== "cloud" && specimen.dataset.amberSurface !== "ink" && "MutationObserver" in window
        ? new MutationObserver(() => renderer?.setBackground(resolveBackground()))
        : null;

    observer?.observe(specimen);
    resizeObserver?.observe(specimen);
    themeObserver?.observe(document.documentElement, { attributes: true, attributeFilter: ["class"] });
    void updatePreference();

    return () => {
      disposed = true;
      generation++;
      events.abort();
      observer?.disconnect();
      resizeObserver?.disconnect();
      themeObserver?.disconnect();
      release();
      loading?.abort();
      loading = null;
      renderer?.dispose();
      canvas?.remove();
      canvas = null;
      showPoster();
    };
  });

  return () => cleanups.forEach((cleanup) => cleanup());
}
