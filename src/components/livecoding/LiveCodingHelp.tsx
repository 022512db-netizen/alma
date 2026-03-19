import { memo } from 'react';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { OverflowContainer } from '@/components/ui/overflow-container';
import { useI18n } from '@/hooks';

export interface LiveCodingHelpProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
}

export const LiveCodingHelp = memo(function LiveCodingHelp({ open, onOpenChange }: LiveCodingHelpProps) {
    const { t } = useI18n();

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-2xl max-h-[80vh] p-0">
                <DialogHeader className="px-6 pt-6 pb-4">
                    <DialogTitle>{t('liveCoding.helpTitle', 'Live Coding Help')}</DialogTitle>
                    <DialogDescription>{t('liveCoding.helpDescription', 'Quick reference for Strudel live coding patterns')}</DialogDescription>
                </DialogHeader>
                <OverflowContainer className="h-[60vh]">
                    <div className="space-y-6 text-sm px-6 pb-6 pr-4">
                        {/* Keyboard Shortcuts */}
                        <section>
                            <h3 className="font-semibold mb-2">{t('liveCoding.keyboardShortcuts', 'Keyboard Shortcuts')}</h3>
                            <div className="space-y-1 font-mono text-xs bg-muted p-3 rounded-lg">
                                <div className="flex justify-between">
                                    <span>Cmd/Ctrl + Enter</span>
                                    <span className="text-muted-foreground">{t('liveCoding.evaluateAndPlay', 'Evaluate & Play')}</span>
                                </div>
                                <div className="flex justify-between">
                                    <span>Shift + Enter</span>
                                    <span className="text-muted-foreground">{t('liveCoding.evaluateAndPlay', 'Evaluate & Play')}</span>
                                </div>
                            </div>
                        </section>

                        {/* Basic Patterns */}
                        <section>
                            <h3 className="font-semibold mb-2">{t('liveCoding.basicPatterns', 'Basic Patterns')}</h3>
                            <div className="space-y-3">
                                <div>
                                    <code className="block bg-muted p-2 rounded text-xs font-mono">sound("bd sd hh sd")</code>
                                    <p className="text-muted-foreground mt-1">
                                        {t('liveCoding.basicDrumPattern', 'Basic drum pattern: kick, snare, hihat, snare')}
                                    </p>
                                </div>
                                <div>
                                    <code className="block bg-muted p-2 rounded text-xs font-mono">note("c4 e4 g4 b4")</code>
                                    <p className="text-muted-foreground mt-1">{t('liveCoding.melodicPattern', 'Melodic pattern with notes')}</p>
                                </div>
                                <div>
                                    <code className="block bg-muted p-2 rounded text-xs font-mono">sound("bd*4")</code>
                                    <p className="text-muted-foreground mt-1">{t('liveCoding.repeatPattern', 'Repeat 4 times per cycle')}</p>
                                </div>
                            </div>
                        </section>

                        {/* Mini Notation */}
                        <section>
                            <h3 className="font-semibold mb-2">{t('liveCoding.miniNotation', 'Mini Notation')}</h3>
                            <div className="space-y-2 text-xs">
                                <div className="grid grid-cols-2 gap-2">
                                    <div className="bg-muted p-2 rounded">
                                        <code>[a b]</code>
                                        <p className="text-muted-foreground">{t('liveCoding.groupElements', 'Group elements')}</p>
                                    </div>
                                    <div className="bg-muted p-2 rounded">
                                        <code>a*n</code>
                                        <p className="text-muted-foreground">{t('liveCoding.repeatN', 'Repeat n times')}</p>
                                    </div>
                                    <div className="bg-muted p-2 rounded">
                                        <code>a/n</code>
                                        <p className="text-muted-foreground">{t('liveCoding.slowN', 'Slow down by n')}</p>
                                    </div>
                                    <div className="bg-muted p-2 rounded">
                                        <code>~</code>
                                        <p className="text-muted-foreground">{t('liveCoding.rest', 'Rest/silence')}</p>
                                    </div>
                                    <div className="bg-muted p-2 rounded">
                                        <code>&lt;a b&gt;</code>
                                        <p className="text-muted-foreground">{t('liveCoding.alternate', 'Alternate each cycle')}</p>
                                    </div>
                                    <div className="bg-muted p-2 rounded">
                                        <code>a?</code>
                                        <p className="text-muted-foreground">{t('liveCoding.random', 'Random 50% chance')}</p>
                                    </div>
                                </div>
                            </div>
                        </section>

                        {/* Effects */}
                        <section>
                            <h3 className="font-semibold mb-2">{t('liveCoding.effects', 'Effects')}</h3>
                            <div className="space-y-2 font-mono text-xs bg-muted p-3 rounded-lg">
                                <div>.lpf(freq) - {t('liveCoding.lowPassFilter', 'Low-pass filter')}</div>
                                <div>.hpf(freq) - {t('liveCoding.highPassFilter', 'High-pass filter')}</div>
                                <div>.gain(vol) - {t('liveCoding.volume', 'Volume (0-1)')}</div>
                                <div>.decay(time) - {t('liveCoding.decay', 'Decay time')}</div>
                                <div>.pan(pos) - {t('liveCoding.pan', 'Stereo position (-1 to 1)')}</div>
                                <div>.speed(n) - {t('liveCoding.speed', 'Playback speed')}</div>
                            </div>
                        </section>

                        {/* Pattern Transformations */}
                        <section>
                            <h3 className="font-semibold mb-2">{t('liveCoding.transformations', 'Transformations')}</h3>
                            <div className="space-y-2 font-mono text-xs bg-muted p-3 rounded-lg">
                                <div>.fast(n) - {t('liveCoding.speedUp', 'Speed up by n')}</div>
                                <div>.slow(n) - {t('liveCoding.slowDown', 'Slow down by n')}</div>
                                <div>.rev() - {t('liveCoding.reverse', 'Reverse pattern')}</div>
                                <div>.sometimes(fn) - {t('liveCoding.sometimes', 'Apply 50% of the time')}</div>
                                <div>.stack(...) - {t('liveCoding.stack', 'Play patterns together')}</div>
                            </div>
                        </section>

                        {/* Examples */}
                        <section>
                            <h3 className="font-semibold mb-2">{t('liveCoding.examples', 'Examples')}</h3>
                            <div className="space-y-3">
                                <div>
                                    <p className="text-muted-foreground mb-1">{t('liveCoding.houseBeat', 'House Beat:')}</p>
                                    <code className="block bg-muted p-2 rounded text-xs font-mono whitespace-pre">
                                        {`stack(
  sound("bd ~ bd ~"),
  sound("~ sd ~ sd"),
  sound("hh*4")
)`}
                                    </code>
                                </div>
                                <div>
                                    <p className="text-muted-foreground mb-1">{t('liveCoding.synthMelody', 'Synth Melody:')}</p>
                                    <code className="block bg-muted p-2 rounded text-xs font-mono whitespace-pre">
                                        {`note("c3 e3 g3 b3")
  .s("sawtooth")
  .lpf(800)
  .decay(0.2)`}
                                    </code>
                                </div>
                            </div>
                        </section>

                        {/* Resources */}
                        <section>
                            <h3 className="font-semibold mb-2">{t('liveCoding.resources', 'Resources')}</h3>
                            <div className="text-muted-foreground">
                                <p>{t('liveCoding.strudelDocs', 'Full documentation at: https://strudel.cc/learn')}</p>
                            </div>
                        </section>
                    </div>
                </OverflowContainer>
            </DialogContent>
        </Dialog>
    );
});

export default LiveCodingHelp;
