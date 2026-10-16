# Graph Rice frame versions

The outer GRF2 container and channel APIs remain unchanged. Inner GRRB frames
carry a version byte at offset 4:

- Version 1 contains Predictive Rice channel payloads.
- Version 2 allows Predictive Rice or LPC-Rice payloads, identified by their
  payload magic. Parent-channel reconstruction is unchanged.
- Version 3 uses compact entries: channel ID (uint16), parent (int16), payload
  size (uint32), then a Q12 coefficient (int32) only when a parent exists.
  Payload offsets are cumulative from the end of the header. Header and bundle
  CRCs remain present. Version 3 permits the same payload models as version 2.

The encoder retains the Rice parent search, then evaluates LPC on that winning
residual and on the independent channel. It chooses LPC only when its complete
payload is strictly smaller. Channel 0 also compares Rice with LPC. Training
LPC for every candidate parent was rejected because of excessive time and
allocation cost on the 64-channel real recording.

The decoder continues to read version 1 and 2 frames. Older decoders reject
version 3; deploy updated readers before writing compact frames.
