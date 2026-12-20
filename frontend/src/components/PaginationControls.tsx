import { Rows3 } from 'lucide-react';

interface PaginationControlsProps {
  totalItems: number;
  currentPage: number;
  totalPages: number;
  pageSize: number;
  onPageSizeChange: (size: number) => void;
  onPreviousPage: () => void;
  onNextPage: () => void;
}

const PAGE_SIZES = [10, 20, 50, 100];

export function PaginationControls({
  totalItems,
  currentPage,
  totalPages,
  pageSize,
  onPageSizeChange,
  onPreviousPage,
  onNextPage,
}: PaginationControlsProps) {
  const start = totalItems === 0 ? 0 : (currentPage - 1) * pageSize + 1;
  const end = Math.min(totalItems, currentPage * pageSize);

  return (
    <div className="pagination-container switchacc-pagination">
      <div className="pagination-info">
        Hiển thị {start} - {end} trong tổng số {totalItems} bản ghi
      </div>

      <div className="pagination-controls">
        <div className="switchacc-page-size-pill">
          <Rows3 size={13} />
          <select
            value={pageSize}
            onChange={(e) => onPageSizeChange(Number(e.target.value))}
            aria-label="Số bản ghi mỗi trang"
          >
            {PAGE_SIZES.map((sz) => (
              <option key={sz} value={sz}>
                {sz} bản ghi/trang
              </option>
            ))}
          </select>
        </div>

        <div className="pagination-buttons">
          <button
            type="button"
            className="pagination-btn"
            onClick={onPreviousPage}
            disabled={currentPage <= 1}
          >
            Trang trước
          </button>
          <span className="pagination-page">
            Trang {currentPage} / {Math.max(1, totalPages)}
          </span>
          <button
            type="button"
            className="pagination-btn"
            onClick={onNextPage}
            disabled={currentPage >= totalPages}
          >
            Trang sau
          </button>
        </div>
      </div>
    </div>
  );
}
