import { useLayoutEffect, useRef, type ReactNode } from "react";

import { cn } from "../../lib/utils.ts";
import { MOMENT_COLUMNS } from "./moments-view.ts";

/** Measure all cards first, then write row spans together to avoid read/write layout thrashing. */
function measureBatch(cards: Iterable<Element>) {
  const updates: Array<{ item: HTMLElement; span: number }> = [];

  for (const card of cards) {
    const item = card.parentElement;

    if (item === null) {
      continue;
    }

    const gap = Number.parseFloat(getComputedStyle(item).paddingBottom) || 0;
    const span = Math.ceil(card.getBoundingClientRect().height + gap);

    updates.push({ item, span });
  }

  for (const { item, span } of updates) {
    item.style.gridRowEnd = `span ${span}`;
  }
}

/** Pack in reading order, filling the shortest column. Ordinary grid is the fallback in older webviews. */
export function MomentGrid({ columns, label, children }: { columns: keyof typeof MOMENT_COLUMNS; label: string; children: ReactNode }) {
  const grid = useRef<HTMLUListElement>(null);

  useLayoutEffect(() => {
    const element = grid.current;

    if (element === null || typeof ResizeObserver === "undefined") {
      return;
    }

    const list = element;

    list.dataset.masonry = "true";

    const pending = new Set<Element>();
    const observed = new Set<Element>();
    let frame: number | undefined;

    // Write after the observer has finished delivering sizes, avoiding a resize loop in the same frame.
    const resizeObserver = new ResizeObserver((entries) => {
      for (const entry of entries) {
        pending.add(entry.target);
      }

      if (frame !== undefined) {
        return;
      }

      frame = requestAnimationFrame(() => {
        frame = undefined;
        measureBatch(pending);
        pending.clear();
      });
    });

    function syncChildren() {
      const current = new Set<Element>();
      const added: Element[] = [];

      for (const item of list.children) {
        const card = item.firstElementChild;

        if (card === null) {
          continue;
        }

        current.add(card);

        if (!observed.has(card)) {
          observed.add(card);
          resizeObserver.observe(card);
          added.push(card);
        }
      }

      for (const card of observed) {
        if (!current.has(card)) {
          observed.delete(card);
          pending.delete(card);
          resizeObserver.unobserve(card);
        }
      }

      if (added.length > 0) {
        measureBatch(added);
      }
    }

    syncChildren();

    const mutationObserver = typeof MutationObserver === "undefined" ? null : new MutationObserver(syncChildren);

    mutationObserver?.observe(element, { childList: true });

    return () => {
      mutationObserver?.disconnect();
      resizeObserver.disconnect();

      if (frame !== undefined) {
        cancelAnimationFrame(frame);
      }
    };
  }, []);

  useLayoutEffect(() => {
    const element = grid.current;

    if (element === null || element.dataset.masonry !== "true") {
      return;
    }

    const cards: Element[] = [];

    for (const item of element.children) {
      if (item.firstElementChild !== null) {
        cards.push(item.firstElementChild);
      }
    }

    measureBatch(cards);
  }, [columns]);

  return (
    <ul ref={grid} aria-label={label} className={cn("grid items-start gap-x-5 @4xl:gap-x-6 data-[masonry=true]:auto-rows-[1px]", MOMENT_COLUMNS[columns])}>
      {children}
    </ul>
  );
}
