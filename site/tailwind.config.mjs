/** @type {import('tailwindcss').Config} */
export default {
  content: ['./src/**/*.{astro,html,js,jsx,md,mdx,svelte,ts,tsx,vue}'],
  darkMode: 'class',
  theme: {
    extend: {
      fontFamily: {
        sans: [
          '-apple-system',
          'BlinkMacSystemFont',
          '"SF Pro Display"',
          '"SF Pro Text"',
          '"Helvetica Neue"',
          '"PingFang SC"',
          '"Hiragino Sans GB"',
          '"Microsoft YaHei"',
          'system-ui',
          'sans-serif',
        ],
        mono: [
          'ui-monospace',
          '"SF Mono"',
          '"JetBrains Mono"',
          '"Cascadia Code"',
          'Menlo',
          'Monaco',
          'Consolas',
          'monospace',
        ],
      },
      colors: {
        // Grabby desktop app palette (nativeui/theme.go)
        accent: '#fa2d48',
        'accent-hover': '#ff4a61',
        'accent-pressed': '#e01f39',
        'accent-light': '#ff6b7a',
        ink: '#1d1d1f',
        paper: '#ffffff',
        surf: '#f7f7f9',
        'surf-elevated': '#f3f3f6',
        bord: '#e7e7ec',
        'bord-light': '#ececf0',
        mute: '#6e6e73',
        'mute-dim': '#8e8e93',
        success: '#30a46c',
        warning: '#b26a00',
        danger: '#d70015',
      },
      borderRadius: {
        app: '10px',
      },
    },
  },
  plugins: [],
};
