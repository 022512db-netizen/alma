import { Button } from '@/components/ui/button';
import { useNavigate } from 'react-router-dom';

export function Main() {
    const navigate = useNavigate();
    return (
        <div>
            <h1>Alma</h1>
            Hello World
            <Button variant="link" onClick={() => navigate('/about')}>
                About
            </Button>
        </div>
    );
}
