.text
.globl _start
_start:
	movz	w8, #0x3c00
	movk	w8, #0x1286, lsl #16
	ldr	w9, [x8]
	orr	w9, w9, #2
	str	w9, [x8]
1:	b	1b
