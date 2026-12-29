/** @type {import('tailwindcss').Config} */
export default {
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
  future: {
    hoverOnlyWhenSupported: true,
  },
  theme: {
    extend: {
      colors: {
        canvas: "#FAFAFA",
        paper: "#FFFFFF",
        ink: "#232323",
        muted: "#666666",
        faint: "#737373",
        line: "#E5E5E5",
        rest: "#C9C9C9",
        accent: "#EA580C",
        "accent-hover": "#D9520B",
        "accent-dark": "#C2410C",
        kicker: "#646464",
        mark: "#F8C5AA",
        key: {
          DEFAULT: "#F3F3F3",
          hover: "#EAEAEA",
          line: "#C7C7C7",
          "line-hover": "#BDBDBD",
          text: "#484848",
        },
      },
      fontFamily: {
        sans: ["Inter", "system-ui", "sans-serif"],
        // Ligatures would join "--" and "->" in the commands people copy.
        mono: [
          ["JetBrains Mono", "ui-monospace", "monospace"],
          { fontFeatureSettings: '"liga" 0, "calt" 0' },
        ],
        display: ["Geist Mono", "ui-monospace", "monospace"],
      },
      transitionTimingFunction: {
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
      },
      animation: {
        "fade-up": "fade-up 500ms cubic-bezier(0.23, 1, 0.32, 1) both",
        fade: "fade 200ms ease both",
      },
    },
  },
  plugins: [],
};
