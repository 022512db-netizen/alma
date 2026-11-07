package app

// The RTK chart's tip (m1): RTKSavingsSettings' <Tooltip
// id="rtk-chart-tooltip" /> is react-tooltip 5.30, the same tip the Usage
// charts draw with usSTip: one tip for every bar, moving to the hovered
// one with no transition, fading to opacity .9 over 0.15s ease-out and,
// once the pointer leaves the bars, back to 0 over 0.15s ease-in where it
// last was.
var m1RtkTip usSTip
