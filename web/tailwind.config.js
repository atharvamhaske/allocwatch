const shade = (percent) => `color-mix(in srgb, var(--ink) ${percent}%, transparent)`;

/** @type {import('tailwindcss').Config} */
const config = {
  content: ["./src/**/*.{ts,tsx}"],
  future: {
    hoverOnlyWhenSupported: true,
  },
  theme: {
    extend: {
      colors: {
        // The values are the CSS variables in src/app/globals.css.
        canvas: "var(--canvas)",
        paper: "var(--paper)",
        ink: "var(--ink)",
        muted: "var(--muted)",
        faint: "var(--faint)",
        line: "var(--line)",
        rest: "var(--rest)",
        accent: "var(--accent)",
        "accent-dark": "var(--accent-dark)",
        mark: "var(--mark)",
        key: {
          DEFAULT: "var(--key)",
          hover: "var(--key-hover)",
          line: "var(--key-line)",
          "line-hover": "var(--rest)",
          text: "var(--muted)",
        },
      },
      boxShadow: {
        raised: [
          "inset 0 2px 1px rgb(255 255 255 / 0.25)",
          "inset 0 -3px 1px rgb(0 0 0 / 0.09)",
          `0 0 0 4px ${shade(3)}`,
          `0 2px 3px ${shade(13)}`,
          `0 5px 10px ${shade(7)}`,
        ].join(", "),
        pressed: [
          "inset 0 1px 3px rgb(0 0 0 / 0.14)",
          "inset 0 -1px 0 rgb(255 255 255 / 0.12)",
          `0 0 0 4px ${shade(3)}`,
          `0 1px 2px ${shade(7)}`,
        ].join(", "),
      },
      fontFamily: {
        sans: ["var(--font-inter)", "system-ui", "sans-serif"],
        // Ligatures would join "--" and "->" in the commands people copy.
        mono: [
          ["var(--font-jetbrains-mono)", "ui-monospace", "monospace"],
          { fontFeatureSettings: '"liga" 0, "calt" 0' },
        ],
        display: ["var(--font-geist-mono)", "ui-monospace", "monospace"],
        round: ["var(--font-open-runde)", "var(--font-inter)", "sans-serif"],
      },
      transitionTimingFunction: {
        // A color or opacity change. Anything that moves asks for ease-out.
        DEFAULT: "ease",
        out: "cubic-bezier(0.23, 1, 0.32, 1)",
        "in-out": "cubic-bezier(0.77, 0, 0.175, 1)",
      },
      keyframes: {
        "fade-up": {
          from: { opacity: "0", transform: "translateY(8px)" },
          to: { opacity: "1", transform: "translateY(0)" },
        },
        fade: {
          from: { opacity: "0" },
          to: { opacity: "1" },
        },
        rise: {
          from: { opacity: "0", transform: "translateY(12px)" },
          to: { opacity: "1", transform: "translateY(0)" },
        },
        pop: {
          from: { opacity: "0", transform: "scale(0.9)" },
          to: { opacity: "1", transform: "scale(1)" },
        },
        wipe: {
          from: { clipPath: "inset(0 100% 0 0)" },
          to: { clipPath: "inset(0 0 0 0)" },
        },
        extend: {
          from: { transform: "translateX(-100%)" },
          to: { transform: "translateX(0)" },
        },
      },
      animation: {
        "fade-up": "fade-up 250ms cubic-bezier(0.23, 1, 0.32, 1) both",
        fade: "fade 150ms ease both",
        // For the landing page, which people see once. App screens use the two above.
        rise: "rise 600ms cubic-bezier(0.23, 1, 0.32, 1) both",
        pop: "pop 300ms cubic-bezier(0.23, 1, 0.32, 1) both",
        wipe: "wipe 600ms cubic-bezier(0.77, 0, 0.175, 1) both",
        extend: "extend 600ms cubic-bezier(0.77, 0, 0.175, 1) both",
      },
    },
  },
  plugins: [],
};

export default config;
