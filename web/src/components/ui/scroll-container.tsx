'use client';

import { cn } from 'cn';
import * as React from 'react';

function ScrollContainer({
  className,
  ref,
  ...props
}: React.ComponentProps<'div'>) {
  const containerRef = React.useRef<HTMLDivElement | null>(null);

  const setRef = React.useCallback(
    (node: HTMLDivElement | null) => {
      containerRef.current = node;
      if (typeof ref === 'function') {
        ref(node);
      } else if (ref) {
        ref.current = node;
      }
    },
    [ref],
  );

  React.useEffect(() => {
    const container = containerRef.current;
    if (!container) {
      return;
    }
    let target = container.scrollLeft;
    let current = target;
    let frame = 0;
    let lastTime = 0;
    let animating = false;

    const step = (time: number) => {
      const maxScroll = Math.max(
        0,
        container.scrollWidth - container.clientWidth,
      );
      target = Math.max(0, Math.min(target, maxScroll));
      if (lastTime === 0) {
        lastTime = time;
      }
      const elapsed = Math.min(64, time - lastTime);
      lastTime = time;
      const factor = 1 - Math.pow(0.82, elapsed / (1000 / 60));
      const diff = target - current;
      if (Math.abs(diff) < 0.4) {
        current = target;
        container.scrollLeft = current;
        frame = 0;
        lastTime = 0;
        animating = false;
        return;
      }
      current += diff * factor;
      container.scrollLeft = current;
      frame = requestAnimationFrame(step);
    };

    const handleWheel = (event: WheelEvent) => {
      if (!event.shiftKey) {
        return;
      }
      const maxScroll = container.scrollWidth - container.clientWidth;
      if (maxScroll <= 0) {
        return;
      }
      const raw = event.deltaY !== 0 ? event.deltaY : event.deltaX;
      if (raw === 0) {
        return;
      }
      event.preventDefault();
      if (!animating) {
        current = container.scrollLeft;
        target = current;
        animating = true;
      }
      const scale =
        event.deltaMode === 1
          ? 20
          : event.deltaMode === 2
            ? container.clientHeight
            : 1;
      target = Math.max(0, Math.min(target + raw * scale, maxScroll));
      if (frame === 0) {
        lastTime = 0;
        frame = requestAnimationFrame(step);
      }
    };

    const handleScroll = () => {
      if (!animating) {
        current = container.scrollLeft;
        target = current;
      }
    };

    const handlePointerDown = () => {
      if (frame !== 0) {
        cancelAnimationFrame(frame);
        frame = 0;
      }
      lastTime = 0;
      animating = false;
      current = container.scrollLeft;
      target = current;
    };

    container.addEventListener('wheel', handleWheel, { passive: false });
    container.addEventListener('scroll', handleScroll, { passive: true });
    container.addEventListener('pointerdown', handlePointerDown);
    return () => {
      if (frame !== 0) {
        cancelAnimationFrame(frame);
      }
      container.removeEventListener('wheel', handleWheel);
      container.removeEventListener('scroll', handleScroll);
      container.removeEventListener('pointerdown', handlePointerDown);
    };
  }, []);

  return (
    <div ref={setRef} className={cn('overflow-auto', className)} {...props} />
  );
}

export { ScrollContainer };
