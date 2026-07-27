package wxchannels

import scraper "wx_channel/pkg/scraper/wxchannels"

// ChannelsObject is a type alias re-exporting the scraper's ChannelsObject.
type ChannelsObject = scraper.ChannelsObject

// NewVideoDecryptor returns a new video decryptor from the scraper package.
func NewVideoDecryptor() *scraper.ChannelsVideoDecryptor {
	return scraper.NewChannelsVideoDecryptor()
}
