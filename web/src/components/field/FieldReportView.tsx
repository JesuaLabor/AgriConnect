import React, { useId } from 'react';
import { Icon } from '../Icon';
import { PixelMap } from './PixelMap';
import type { FieldReport } from '../../types/fieldReport';
import { CONFIDENCE_LABEL, CROP_LABEL, HEALTH_LABEL, watchLabel, chartPoints, dayText, reportCsv, sharesText } from './reportUtils';

interface Props {
  report: FieldReport;
  onPlanNext: (previousCrop: string) => void;
  onDraw: () => void;
}

const W = 600;
const H = 200;

const Chart: React.FC<{ report: FieldReport }> = ({ report }) => {
  const pts = chartPoints(report, W, H);
  const id = useId();
  if (pts.length === 0) return null;
  const label = `Greenness of the field in ${pts.length} clear satellite photos from ${dayText(report.from)} to ${dayText(report.to)}. Higher is greener.`;
  return (
    <figure className="fr-chart">
      <svg viewBox={`0 0 ${W} ${H}`} role="img" aria-labelledby={id} preserveAspectRatio="xMidYMid meet">
        <title id={id}>{label}</title>
        {[0, 0.25, 0.5, 0.75, 1].map((v) => (
          <g key={v}>
            <line className="fr-grid" x1={28} x2={W - 28} y1={H - 28 - v * (H - 56)} y2={H - 28 - v * (H - 56)} />
            <text className="fr-axis" x={4} y={H - 24 - v * (H - 56)}>{v}</text>
          </g>
        ))}
        <polyline className="fr-line" fill="none" points={pts.map((p) => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' ')} />
        {pts.map((p) => <circle key={p.date} className="fr-dot" cx={p.x} cy={p.y} r={3.5} />)}
      </svg>
      <figcaption className="fr-help">Each dot is one clear photo. The line is how green the field was; a rise is a crop growing, a fall is harvest or trouble.</figcaption>
      <details className="fr-details">
        <summary>Show the numbers</summary>
        <div className="fr-table-wrap" role="region" aria-label="Photo numbers" tabIndex={0}>
          <table className="fr-table">
            <thead><tr><th scope="col">Photo date</th><th scope="col">Greenness</th><th scope="col">Clear</th><th scope="col">Water</th><th scope="col">Bare soil</th></tr></thead>
            <tbody>
              {report.observations.map((o) => (
                <tr key={o.date}><th scope="row">{dayText(o.date)}</th><td>{o.ndvi.toFixed(2)}</td><td>{Math.round(o.clearPct)}%</td><td>{Math.round(o.waterPct)}%</td><td>{Math.round(o.barePct)}%</td></tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </figure>
  );
};

export const FieldReportView: React.FC<Props> = ({ report, onPlanNext, onDraw }) => {
  const a = report.analysis;

  const download = () => {
    const url = URL.createObjectURL(new Blob([reportCsv(report)], { type: 'text/csv;charset=utf-8' }));
    const link = document.createElement('a');
    link.href = url;
    link.download = `field-report-${report.to}.csv`;
    link.click();
    URL.revokeObjectURL(url);
  };

  if (!a) {
    return (
      <div className="fr-card" role="status">
        <p>We read {report.scenesUsed} clear photos, which is not enough to say anything about this field. {report.note}</p>
        <button type="button" className="btn btn-secondary" onClick={onDraw}><Icon name="map" /> Draw another field</button>
      </div>
    );
  }

  const unclear = a.crop.crop === 'unclear';
  return (
    <article className="fr-report fr-print" aria-label="Field report">
      <div className="cal-alert fr-notice" role="note">
        <span><Icon name="info" /> <strong>Pilot estimate.</strong> {report.disclaimer}</span>
      </div>

      <section className="fr-card" aria-labelledby="fr-crop">
        <h2 id="fr-crop" className="fr-h">What is growing</h2>
        <p className="fr-big">{CROP_LABEL[a.crop.crop]}</p>
        {!unclear && a.crop.confidence && <p className={`fr-badge fr-badge--${a.crop.confidence}`}>{CONFIDENCE_LABEL[a.crop.confidence]}</p>}
        <ul className="fr-list">{a.crop.reasons.map((r) => <li key={r}>{r}</li>)}</ul>
        {sharesText(a) && <p className="fr-help">By pixel: {sharesText(a)}.{a.pixels?.verdict === 'partly' && ' The rest is not clearly any crop we read.'}</p>}
        {a.pixels?.map && <PixelMap pixels={a.pixels} />}
        <p className="fr-help">Field size {report.areaHa.toFixed(2)} ha. Read from {report.scenesUsed} clear photos between {dayText(report.from)} and {dayText(report.to)}.{a.outline.pixels > 0 && ` Each photo rests on about ${a.outline.pixels} pixels inside your field, kept away from its edge.`}</p>
      </section>

      <div className="fr-grid2">
        <section className="fr-card" aria-labelledby="fr-health">
          <h2 id="fr-health" className="fr-h">Health</h2>
          <p className={`fr-big fr-health--${a.health.status}`}>{HEALTH_LABEL[a.health.status]}</p>
          <p className="fr-help">{a.health.basis}</p>
        </section>
        <section className="fr-card" aria-labelledby="fr-watch">
          <h2 id="fr-watch" className="fr-h">Last 30 days</h2>
          <p className={`fr-big fr-watch--${a.watch.status}`}>{watchLabel(a)}</p>
          <p className="fr-help">{a.watch.message}</p>
        </section>
      </div>

      {a.stage && a.crop.crop === 'rice' && (
        <section className="fr-card" aria-labelledby="fr-stage">
          <h2 id="fr-stage" className="fr-h">Rice growth stage</h2>
          <p className="fr-big">{a.stage.current}</p>
        </section>
      )}

      {a.harvest && (
        <section className="fr-card" aria-labelledby="fr-harvest">
          <h2 id="fr-harvest" className="fr-h">Likely harvest</h2>
          <p className="fr-big">{dayText(a.harvest.from)} to {dayText(a.harvest.to)}</p>
          <p className="fr-help">{a.harvest.note}</p>
        </section>
      )}

      <section className="fr-card" aria-labelledby="fr-chart">
        <h2 id="fr-chart" className="fr-h">The photos behind this</h2>
        <Chart report={report} />
        <p className="fr-help">{report.scenesCloudy > 0 ? `${report.scenesCloudy} photos were too cloudy over your field and were left out. ` : ''}{report.scenesFailed > 0 ? `${report.scenesFailed} could not be read. ` : ''}</p>
      </section>

      <section className="fr-card fr-noprint" aria-labelledby="fr-next">
        <h2 id="fr-next" className="fr-h">What next</h2>
        {a.rotation.note && <p className="fr-help">{a.rotation.note}</p>}
        <div className="fr-actions">
          {a.rotation.previousCrop !== undefined && a.rotation.previousCrop !== '' ? (
            <button type="button" className="btn btn-primary" onClick={() => onPlanNext(a.rotation.previousCrop ?? '')}><Icon name="seedling" /> Plan the next crop</button>
          ) : (
            <button type="button" className="btn btn-secondary" onClick={() => onPlanNext('')}><Icon name="seedling" /> Open the Rotation Planner</button>
          )}
          <button type="button" className="btn btn-secondary" onClick={() => window.print()}><Icon name="file" /> Print or save as PDF</button>
          <button type="button" className="btn btn-secondary" onClick={download}><Icon name="download" /> Download spreadsheet (CSV)</button>
          <button type="button" className="btn btn-secondary" onClick={onDraw}><Icon name="map" /> Draw another field</button>
        </div>
      </section>
    </article>
  );
};
