package provider

import (
	"encoding/binary"
	"image"
	"image/color"
)

// JPEG encoders discard EXIF. Apply its orientation before resizing so a
// portrait photo does not become sideways when its metadata is removed.
func jpegOrientation(data []byte) int {
	if len(data) < 2 || data[0] != 0xff || data[1] != 0xd8 {
		return 1
	}
	for at := 2; at+4 <= len(data); {
		if data[at] != 0xff {
			break
		}
		marker := data[at+1]
		if marker == 0xff {
			at++
			continue
		}
		if marker == 0xda || marker == 0xd9 {
			break
		}
		if marker == 0x01 || marker >= 0xd0 && marker <= 0xd7 {
			at += 2
			continue
		}
		size := int(binary.BigEndian.Uint16(data[at+2 : at+4]))
		if size < 2 || size > len(data)-at-2 {
			break
		}
		segment := data[at+4 : at+2+size]
		if marker == 0xe1 && len(segment) >= 14 && string(segment[:6]) == "Exif\x00\x00" {
			tiff := segment[6:]
			var order binary.ByteOrder
			switch string(tiff[:2]) {
			case "II":
				order = binary.LittleEndian
			case "MM":
				order = binary.BigEndian
			default:
				return 1
			}
			if order.Uint16(tiff[2:4]) != 42 {
				return 1
			}
			offset := uint64(order.Uint32(tiff[4:8]))
			if offset+2 > uint64(len(tiff)) {
				return 1
			}
			count := int(order.Uint16(tiff[offset : offset+2]))
			for pos, i := int(offset)+2, 0; i < count && pos+12 <= len(tiff); pos, i = pos+12, i+1 {
				entry := tiff[pos : pos+12]
				if order.Uint16(entry[:2]) == 0x112 && order.Uint16(entry[2:4]) == 3 && order.Uint32(entry[4:8]) == 1 {
					orientation := int(order.Uint16(entry[8:10]))
					if orientation >= 1 && orientation <= 8 {
						return orientation
					}
					return 1
				}
			}
		}
		at += size + 2
	}
	return 1
}

type orientedImage struct {
	source      image.Image
	orientation int
}

func (im orientedImage) ColorModel() color.Model { return im.source.ColorModel() }
func (im orientedImage) Bounds() image.Rectangle {
	bounds := im.source.Bounds()
	if im.orientation >= 5 {
		return image.Rect(0, 0, bounds.Dy(), bounds.Dx())
	}
	return image.Rect(0, 0, bounds.Dx(), bounds.Dy())
}
func (im orientedImage) At(x, y int) color.Color {
	bounds := im.source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	switch im.orientation {
	case 2:
		x = width - 1 - x
	case 3:
		x, y = width-1-x, height-1-y
	case 4:
		y = height - 1 - y
	case 5:
		x, y = y, x
	case 6:
		x, y = y, height-1-x
	case 7:
		x, y = width-1-y, height-1-x
	case 8:
		x, y = width-1-y, x
	}
	return im.source.At(bounds.Min.X+x, bounds.Min.Y+y)
}
