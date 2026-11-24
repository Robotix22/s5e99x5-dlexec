CROSS   ?= aarch64-linux-gnu-
AS      := $(CROSS)as
OBJCOPY := $(CROSS)objcopy

BINS := reset.bin fbpaint.bin

all: $(BINS)

%.bin: %.S
	$(AS) $< -o $*.o
	$(OBJCOPY) -O binary $*.o $@
	rm -f $*.o

clean:
	rm -f *.o *.bin

.PHONY: all clean
