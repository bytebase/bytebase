module.exports = {
  future: {
    // removeDeprecatedGapUtilities: true,
    // purgeLayersByDefault: true,
  },
  content: ["./index.html", "./src/**/*.{vue,js,ts,jsx,tsx}"],
  mode: "jit",
  safelist: [
    // "w-xxx" is used by BBTab
    // "bg-xxx", "text-xxx" is used by BBAttention TaskCheckBadgeBar BBBadge
    // "hover:bg-xxx", "hover:border-xxx" is used by TaskCheckBadgeBar BBBadge
    { pattern: /^w-/ },
    { pattern: /^pl-/ },
    { pattern: /^(bg|border)-gray-/, variants: ["hover"] },
    { pattern: /^(bg|border)-blue-/, variants: ["hover"] },
    { pattern: /^(bg|border)-yellow-/, variants: ["hover"] },
    { pattern: /^(bg|border)-red-/, variants: ["hover"] },
    { pattern: /^(bg|border)-indigo-/, variants: ["hover"] },
    { pattern: /^text-indigo-/ },
    { pattern: /^text-gray-/ },
    { pattern: /^text-blue-/ },
    { pattern: /^text-yellow-/ },
    { pattern: /^text-red-/ },
    { pattern: /^grid-cols-/ },
    { pattern: /^(uppercase|lowercase|capitalize)$/ },
  ],
  theme: {
    extend: {
      screens: {
        "3xl": "1920px",
        "4xl": "2160px",
      },
      ringColor: {
        accent: "rgb(var(--color-indicator) / <alpha-value>)",
      },
      textColor: {
        accent: "rgb(var(--color-link) / <alpha-value>)",
        "accent-hover-text": "rgb(var(--color-accent-hover-text) / <alpha-value>)",
        "error-text": "rgb(var(--color-error-text) / <alpha-value>)",
        "error-hover-text": "rgb(var(--color-error-hover-text) / <alpha-value>)",
      },
      colors: {
        accent: "rgb(var(--color-accent) / <alpha-value>)",
        "accent-disabled": "rgb(var(--color-accent-disabled) / <alpha-value>)",
        "accent-hover": "rgb(var(--color-accent-hover) / <alpha-value>)",
        "accent-text": "rgb(var(--color-accent-text) / <alpha-value>)",
        indicator: "rgb(var(--color-indicator) / <alpha-value>)",
        "indicator-text": "rgb(var(--color-indicator-text) / <alpha-value>)",
        "control-outline": "rgb(var(--color-control-outline) / <alpha-value>)",

        main: "rgb(var(--color-main) / <alpha-value>)",
        "main-hover": "rgb(var(--color-main-hover) / <alpha-value>)",
        "main-text": "rgb(var(--color-main-text) / <alpha-value>)",

        primary: "rgb(var(--color-primary) / <alpha-value>)",
        "primary-text": "rgb(var(--color-primary-text) / <alpha-value>)",
        "primary-hover": "rgb(var(--color-primary-hover) / <alpha-value>)",
        "primary-hover-text": "rgb(var(--color-primary-hover-text) / <alpha-value>)",
        "primary-pressed": "rgb(var(--color-primary-pressed) / <alpha-value>)",
        "primary-pressed-text": "rgb(var(--color-primary-pressed-text) / <alpha-value>)",
        "primary-disabled": "rgb(var(--color-primary-disabled) / <alpha-value>)",
        "primary-disabled-text": "rgb(var(--color-primary-disabled-text) / <alpha-value>)",

        choice: "rgb(var(--color-choice) / <alpha-value>)",
        "choice-text": "rgb(var(--color-choice-text) / <alpha-value>)",
        "choice-bg": "rgb(var(--color-choice-bg) / <alpha-value>)",
        "choice-hover": "rgb(var(--color-choice-hover) / <alpha-value>)",
        "choice-bg-text": "rgb(var(--color-choice-bg-text) / <alpha-value>)",
        selected: "rgb(var(--color-selected) / <alpha-value>)",
        "selected-hover": "rgb(var(--color-selected-hover) / <alpha-value>)",
        "selected-text": "rgb(var(--color-selected-text) / <alpha-value>)",

        control: "rgb(var(--color-control) / <alpha-value>)",
        "control-hover": "rgb(var(--color-control-hover) / <alpha-value>)",

        "control-light": "rgb(var(--color-control-light) / <alpha-value>)",
        "control-light-hover":
          "rgb(var(--color-control-light-hover) / <alpha-value>)",

        "control-bg": "rgb(var(--color-control-bg) / <alpha-value>)",
        "control-bg-hover":
          "rgb(var(--color-control-bg-hover) / <alpha-value>)",

        "control-placeholder":
          "rgb(var(--color-control-placeholder) / <alpha-value>)",

        info: "rgb(var(--color-info) / <alpha-value>)",
        "info-hover": "rgb(var(--color-info-hover) / <alpha-value>)",

        warning: "rgb(var(--color-warning) / <alpha-value>)",
        "warning-hover": "rgb(var(--color-warning-hover) / <alpha-value>)",

        error: "rgb(var(--color-error) / <alpha-value>)",
        "error-hover": "rgb(var(--color-error-hover) / <alpha-value>)",

        success: "rgb(var(--color-success) / <alpha-value>)",
        "success-hover": "rgb(var(--color-success-hover) / <alpha-value>)",

        "classification-level-1":
          "rgb(var(--color-classification-level-1) / <alpha-value>)",
        "classification-level-2":
          "rgb(var(--color-classification-level-2) / <alpha-value>)",
        "classification-level-3":
          "rgb(var(--color-classification-level-3) / <alpha-value>)",
        "classification-level-4":
          "rgb(var(--color-classification-level-4) / <alpha-value>)",
        "classification-level-5":
          "rgb(var(--color-classification-level-5) / <alpha-value>)",

        "link-hover": "rgb(var(--color-link-hover) / <alpha-value>)",

        "block-border": "rgb(var(--color-block-border) / <alpha-value>)",
        "control-border": "rgb(var(--color-control-border) / <alpha-value>)",

        background: "rgb(var(--color-background) / <alpha-value>)",
        sidebar: "rgb(var(--color-sidebar) / <alpha-value>)",
        overlay: "rgb(var(--color-overlay) / <alpha-value>)",

        "dark-bg": "rgb(var(--color-dark-bg) / <alpha-value>)",
        "matrix-green": "rgb(var(--color-matrix-green) / <alpha-value>)",
        "matrix-green-hover":
          "rgb(var(--color-matrix-green-hover) / <alpha-value>)",
      },
      spacing: {
        112: "28rem",
        128: "32rem",
        144: "36rem",
        160: "40rem",
        176: "44rem",
        192: "48rem",
        208: "52rem",
        320: "80rem",
      },
      animation: {
        "ping-slow": "ping-slow 2500ms cubic-bezier(0.4, 0, 0.6, 1) infinite",
      },
      keyframes: {
        "ping-slow": {
          "50%": {
            transform: "scale(3)",
            opacity: "0.05",
          },
          "100%": {
            transform: "scale(3)",
            opacity: "0",
          },
        },
      },
    },
  },
  darkMode: "class",
  variants: {
    extend: {
      ringWidth: ["focus-visible"],
      opacity: ["disabled"],
      backgroundColor: ["disabled"],
      cursor: ["disabled"],
      margin: ["focus"],
      textColor: ["disabled"],
    },
  },
  plugins: [require("@tailwindcss/forms"), require("@tailwindcss/typography")],
};
