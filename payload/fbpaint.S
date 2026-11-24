.text
.globl _start
_start:
	movz	x3, #0x1910, lsl #16
	movk	x3, #0x0030
	movz	w4, #0x1281
	str	w4, [x3]

	movz	x0, #0xfa20, lsl #16
	movz	w1, #0xffff, lsl #16
	movz	x2, #0x0040, lsl #16
1:	str	w1, [x0], #4
	subs	x2, x2, #1
	b.ne	1b

	movz	x5, #0x1910, lsl #16
	movk	x5, #0x0050
	movz	w6, #0x8000, lsl #16
2:	str	w6, [x5]
	b	2b
