import { memo, useLayoutEffect, useRef } from "react";
import "./generation-indicator.css";

const rotationDuration = 850;

export const GenerationIndicator = memo(function GenerationIndicator({label="Generating response"}:{label?:string}) {
  const arcRef = useRef<HTMLSpanElement>(null);

  useLayoutEffect(() => {
    const arc = arcRef.current;
    if (!arc) return;
    if (typeof arc.animate !== "function") {
      arc.classList.add("generation-indicator-fallback");
      return;
    }

    const animation = arc.animate(
      [{ transform: "translateZ(0) rotate(0deg)" }, { transform: "translateZ(0) rotate(360deg)" }],
      { duration: rotationDuration, iterations: Infinity, easing: "linear" },
    );
    animation.currentTime = performance.now() % rotationDuration;
    return () => animation.cancel();
  }, []);

  return <span className="generation-indicator" role="img" aria-label={label}>
    <span ref={arcRef} className="generation-indicator-arc" aria-hidden="true"/>
  </span>;
});
